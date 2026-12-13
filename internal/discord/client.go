// Package discord implements bot.Transport and bot.Community over disgo. It is
// the only package that imports disgo.
//
// An address is a Discord ID followed by "@discord": a user's, a channel's, a
// role's or a server's. Messages are sent to channels, so a recipient is a channel ID.
package discord

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	disgobot "github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/totallynotdavid/botkit/internal/bot"
)

const (
	// maxText is how many characters Discord accepts in one message.
	maxText = 2000
	// maxDownload is the largest attachment Download reads.
	maxDownload = 32 << 20
	// httpTimeout bounds one attachment download.
	httpTimeout = time.Minute
)

var (
	// ErrForeignMedia is returned by Download for media another Transport
	// produced.
	ErrForeignMedia = errors.New("media did not come from this client")

	// ErrNotConnected is returned by calls that need a session outside of one.
	ErrNotConnected = errors.New("not connected to Discord")

	// ErrDownload is wrapped by the error for an attachment Discord did not
	// serve or that is too large.
	ErrDownload = errors.New("cannot download the attachment")
)

var (
	_ bot.Transport = (*Client)(nil)
	_ bot.Community = (*Client)(nil)
)

// Client is a Discord bot user. Its only credential is the token, so it keeps
// nothing in the bot's database.
type Client struct {
	token string
	log   *slog.Logger
	http  *http.Client
	// options are added to disgo's. Tests use them to reach a local server.
	options []disgobot.ConfigOpt

	// mu orders Connect and Disconnect. It is held through the dial.
	mu sync.Mutex
	// session is read without mu, so a send never waits for a dial.
	session atomic.Pointer[session]

	reactions reactions
}

// New returns a Client for the bot user that token belongs to. It does not
// connect.
func New(token string, log *slog.Logger) *Client {
	return &Client{token: token, log: log, http: &http.Client{Timeout: httpTimeout}}
}

func (c *Client) Connect(ctx context.Context, handle func(bot.Event)) error {
	if c.token == "" {
		return &bot.SessionEndedError{
			Reason: bot.NotPaired,
			Remedy: "no Discord bot is configured; set " + KeyToken + " to the bot's token",
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.session.Load() != nil {
		return bot.ErrAlreadyConnected
	}

	started, err := c.open(ctx, handle)
	if err != nil {
		return err
	}

	c.session.Store(started)

	return nil
}

func (c *Client) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()

	running := c.session.Swap(nil)
	if running != nil {
		running.close()
	}
}

func (c *Client) OwnAddress() bot.Address {
	running := c.session.Load()
	if running == nil || running.client.ID() == 0 {
		return ""
	}

	return address(running.client.ID())
}

// SendText sends text to the channel recipient, in several messages when it is
// longer than Discord allows in one.
func (c *Client) SendText(ctx context.Context, recipient bot.Address, text string) error {
	for _, part := range split(text, maxText) {
		err := c.send(ctx, recipient, api.MessageCreate{Content: part})
		if err != nil {
			return fmt.Errorf("send text to %s: %w", recipient, err)
		}
	}

	return nil
}

func (c *Client) SendImage(ctx context.Context, recipient bot.Address, img bot.Image) error {
	caption, more := "", []string(nil)
	if parts := split(img.Caption, maxText); len(parts) > 0 {
		caption, more = parts[0], parts[1:]
	}

	_, extension, _ := strings.Cut(img.MIME, "/")

	err := c.send(ctx, recipient, api.MessageCreate{
		Content: caption,
		Files:   []*api.File{api.NewFile("image."+extension, "", bytes.NewReader(img.Data))},
	})
	if err != nil {
		return fmt.Errorf("send image to %s: %w", recipient, err)
	}

	for _, part := range more {
		err = c.SendText(ctx, recipient, part)
		if err != nil {
			return err
		}
	}

	return nil
}

// React replaces the bot's reaction. Discord keeps every reaction a user adds,
// so the client removes the one it set before.
func (c *Client) React(ctx context.Context, msg bot.Message, emoji string) error {
	disgo, err := c.connected()
	if err != nil {
		return err
	}

	channel, err := parseID(msg.Chat)
	if err != nil {
		return err
	}

	message, err := parseSnowflake(msg.ID)
	if err != nil {
		return err
	}

	previous := c.reactions.get(message)
	if previous == emoji {
		return nil
	}

	if emoji != "" {
		err = disgo.Rest.AddReaction(channel, message, url.PathEscape(emoji), rest.WithCtx(ctx))
		if err != nil {
			return fmt.Errorf("react to message %s: %w", msg.ID, err)
		}
	}

	c.reactions.set(message, emoji)

	if previous != "" {
		err = disgo.Rest.RemoveOwnReaction(channel, message, url.PathEscape(previous), rest.WithCtx(ctx))
		if err != nil {
			return fmt.Errorf("remove the reaction to message %s: %w", msg.ID, err)
		}
	}

	return nil
}

func (c *Client) Download(ctx context.Context, media *bot.Media) ([]byte, error) {
	attachment, ok := media.Raw.(api.Attachment)
	if !ok {
		return nil, ErrForeignMedia
	}

	if attachment.Size > maxDownload {
		return nil, fmt.Errorf("%w: it has %d bytes, more than %d", ErrDownload, attachment.Size, maxDownload)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, attachment.URL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, err)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, err)
	}
	defer response.Body.Close() //nolint:errcheck // a body that was only read has nothing to lose.

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s", ErrDownload, response.Status)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, err)
	}

	if len(data) > maxDownload {
		return nil, fmt.Errorf("%w: it has more than %d bytes", ErrDownload, maxDownload)
	}

	return data, nil
}

func (c *Client) send(ctx context.Context, recipient bot.Address, message api.MessageCreate) error {
	disgo, err := c.connected()
	if err != nil {
		return err
	}

	channel, err := parseID(recipient)
	if err != nil {
		return err
	}

	// Replies repeat what users typed, so they never ping a role or everyone.
	message.AllowedMentions = &api.AllowedMentions{Parse: []api.AllowedMentionType{api.AllowedMentionTypeUsers}}

	_, err = disgo.Rest.CreateMessage(channel, message, rest.WithCtx(ctx))
	if err != nil {
		return fmt.Errorf("create message: %w", err)
	}

	return nil
}

// connected returns disgo's client of the running session.
func (c *Client) connected() (*disgobot.Client, error) {
	running := c.session.Load()
	if running == nil {
		return nil, ErrNotConnected
	}

	return running.client, nil
}

// split cuts text into parts of at most limit characters, at the last newline
// or space of each part when it has one. Blank text has no parts.
func split(text string, limit int) []string {
	var parts []string

	for end := offset(text, limit); end < len(text); end = offset(text, limit) {
		cut := strings.LastIndexByte(text[:end], '\n')
		if cut <= 0 {
			cut = strings.LastIndexByte(text[:end], ' ')
		}

		if cut <= 0 {
			cut = end
		}

		parts = append(parts, text[:cut])
		text = strings.TrimLeft(text[cut:], " \n")
	}

	if strings.TrimSpace(text) != "" {
		parts = append(parts, text)
	}

	return parts
}

// offset is where the character number count starts in text, or the length of
// text when it is shorter.
func offset(text string, count int) int {
	for start := range text {
		if count == 0 {
			return start
		}

		count--
	}

	return len(text)
}
