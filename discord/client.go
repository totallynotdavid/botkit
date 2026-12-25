// Package discord lets a bot run on Discord, signed in as a bot user. A bot
// lists Platform. The package implements messaging.Transport and
// messaging.Community over disgo, and it is the only one that imports it.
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
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	disgobot "github.com/disgoorg/disgo/bot"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"github.com/risinghq/botkit/messaging"
)

const (
	// maxText is how many characters Discord accepts in one message.
	maxText = 2000
	// maxDownload is the largest attachment Download reads.
	maxDownload = 32 << 20
	// httpTimeout bounds one attachment download.
	httpTimeout = time.Minute
	// crosspostTimeout bounds passing a message on to the followers of a channel.
	// Discord allows ten an hour, and disgo would wait for the next one.
	crosspostTimeout = 10 * time.Second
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
	_ messaging.Transport      = (*Client)(nil)
	_ messaging.Community      = (*Client)(nil)
	_ messaging.Roles          = (*Client)(nil)
	_ messaging.Channels       = (*Client)(nil)
	_ messaging.TimeOuts       = (*Client)(nil)
	_ messaging.Calls          = (*Client)(nil)
	_ messaging.CommandMenu    = (*Client)(nil)
	_ messaging.DutyTaker      = (*Client)(nil)
	_ messaging.Replier        = (*Client)(nil)
	_ messaging.Publisher      = (*Client)(nil)
	_ messaging.Invites        = (*Client)(nil)
	_ messaging.Stickers       = (*Client)(nil)
	_ messaging.StickerReplier = (*Client)(nil)
	_ messaging.AudioSender    = (*Client)(nil)
	_ messaging.AudioReplier   = (*Client)(nil)
	_ messaging.FileSender     = (*Client)(nil)
	_ messaging.FileReplier    = (*Client)(nil)
	_ messaging.Polls          = (*Client)(nil)
	_ messaging.PollReplier    = (*Client)(nil)
	_ messaging.Self           = (*Client)(nil)
	_ messaging.Identified     = (*Client)(nil)
	_ messaging.Typist         = (*Client)(nil)
)

// Client is a Discord bot user. Its only credential is the token, so it keeps
// nothing in the bot's database.
type Client struct {
	token string
	log   *slog.Logger
	http  *http.Client
	// options are added to disgo's. Tests use them to reach a local server.
	options []disgobot.ConfigOpt

	// mu orders Connect and Disconnect, and guards offered and duties. It is held
	// through the dial.
	mu      sync.Mutex
	offered []messaging.CommandSpec
	duties  messaging.Duties
	// session is read without mu, so a send never waits for a dial.
	session atomic.Pointer[session]

	reactions    reactions
	interactions interactions
}

// New returns a Client for the bot user that token belongs to. It does not
// connect.
func New(token string, log *slog.Logger) *Client {
	return &Client{token: token, log: log, http: &http.Client{Timeout: httpTimeout}}
}

func (c *Client) Connect(ctx context.Context, handle func(messaging.Event)) error {
	if c.token == "" {
		return &messaging.SessionEndedError{
			Reason: messaging.NotPaired,
			Remedy: "no Discord bot is configured; set " + KeyToken + " to the bot's token",
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.session.Load() != nil {
		return messaging.ErrAlreadyConnected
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

// SendText sends text to the channel recipient, in several messages when it is
// longer than Discord allows in one.
func (c *Client) SendText(
	ctx context.Context, recipient messaging.Address, text string,
) (messaging.Sent, error) {
	created, err := c.send(ctx, recipient, textMessages(text))
	sent := sentTo(recipient, created)

	if err != nil {
		return sent, fmt.Errorf("send text to %s: %w", recipient, err)
	}

	return sent, nil
}

// EditText replaces the text of sent. A longer text goes on in new messages at
// the end of the channel, and a shorter one deletes the messages left over.
func (c *Client) EditText(ctx context.Context, sent messaging.Sent, text string) (messaging.Sent, error) {
	disgo, err := c.connected()
	if err != nil {
		return sent, err
	}

	channel, err := parseID(sent.Chat)
	if err != nil {
		return sent, err
	}

	messages := textMessages(text)
	kept := min(len(messages), len(sent.IDs))

	for index, sentID := range sent.IDs {
		message, err := parseSnowflake(sentID)
		if err != nil {
			return sent, err
		}

		if index < kept {
			_, err = disgo.Rest.UpdateMessage(channel, message, api.MessageUpdate{
				Content: &messages[index].Content, AllowedMentions: pingUsers(),
			}, rest.WithCtx(ctx))
		} else {
			err = disgo.Rest.DeleteMessage(channel, message, rest.WithCtx(ctx))
		}

		if err != nil {
			return sent, fmt.Errorf("edit message %s: %w", sentID, err)
		}
	}

	added, err := c.send(ctx, sent.Chat, messages[kept:])
	edited := messaging.Sent{
		Chat: sent.Chat,
		IDs:  slices.Concat(sent.IDs[:kept], sentTo(sent.Chat, added).IDs),
	}

	if err != nil {
		return edited, fmt.Errorf("send the rest of the text: %w", err)
	}

	return edited, nil
}

func sentTo(chat messaging.Address, created []*api.Message) messaging.Sent {
	sent := messaging.Sent{Chat: chat}
	for _, message := range created {
		sent.IDs = append(sent.IDs, message.ID.String())
	}

	return sent
}

// Publish sends text to the channel recipient. If it is an announcement channel,
// the servers that follow it get the text too.
func (c *Client) Publish(ctx context.Context, recipient messaging.Address, text string) error {
	sent, err := c.send(ctx, recipient, textMessages(text))
	if err != nil {
		return fmt.Errorf("publish text to %s: %w", recipient, err)
	}

	disgo, err := c.connected()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, crosspostTimeout)
	defer cancel()

	for _, message := range sent {
		_, isNews := disgo.Caches.GuildNewsChannel(message.ChannelID)
		if !isNews {
			break
		}

		_, err = disgo.Rest.CrosspostMessage(message.ChannelID, message.ID, rest.WithCtx(ctx))
		if err != nil {
			c.log.WarnContext(ctx, "the servers that follow the channel did not get the message",
				"channel", recipient, "error", err)

			break
		}
	}

	return nil
}

// SelfAddress returns the connected bot user's Discord address, or "" when
// disconnected.
func (c *Client) SelfAddress() messaging.Address {
	running, err := c.running()
	if err != nil {
		return ""
	}

	return address(running.client.ID())
}

// Accounts returns the bot user.
func (c *Client) Accounts() []messaging.Account {
	account := messaging.Account{Service: serviceName}

	running, err := c.running()
	if err != nil {
		return []messaging.Account{account}
	}

	account.Connected = running.isReady()

	if self, isKnown := running.client.Caches.SelfUser(); isKnown {
		account.Name, account.Handle = self.EffectiveName(), "@"+self.Username
	}

	return []messaging.Account{account}
}

// SendImage sends img to the channel recipient.
func (c *Client) SendImage(ctx context.Context, recipient messaging.Address, img messaging.Image) error {
	_, err := c.send(ctx, recipient, imageMessages(img))
	if err != nil {
		return fmt.Errorf("send image to %s: %w", recipient, err)
	}

	return nil
}

// SendSticker sends sticker as a WebP attachment to the channel recipient.
func (c *Client) SendSticker(ctx context.Context, recipient messaging.Address, sticker messaging.Sticker) error {
	_, err := c.send(ctx, recipient, stickerMessages(sticker))
	if err != nil {
		return fmt.Errorf("send sticker to %s: %w", recipient, err)
	}

	return nil
}

// SendPoll sends poll to the channel recipient.
func (c *Client) SendPoll(ctx context.Context, recipient messaging.Address, poll messaging.Poll) error {
	_, err := c.send(ctx, recipient, pollMessages(poll))
	if err != nil {
		return fmt.Errorf("send poll to %s: %w", recipient, err)
	}

	return nil
}

// SendAudio sends audio as an attachment to the channel recipient.
func (c *Client) SendAudio(ctx context.Context, recipient messaging.Address, audio messaging.Audio) error {
	_, err := c.send(ctx, recipient, audioMessages(audio))
	if err != nil {
		return fmt.Errorf("send audio to %s: %w", recipient, err)
	}

	return nil
}

// SendFile sends file as an attachment to the channel recipient.
func (c *Client) SendFile(ctx context.Context, recipient messaging.Address, file messaging.File) error {
	_, err := c.send(ctx, recipient, fileMessages(file))
	if err != nil {
		return fmt.Errorf("send file to %s: %w", recipient, err)
	}

	return nil
}

// labelledLink also matches code, without its groups, so that code stays as written.
var labelledLink = regexp.MustCompile("(?s:```.*?```)|`[^`\n]+`|" + `(\[[^\]\n]+\]\()(https?://[^)\s]+)\)`)

// hidePreviews keeps Discord from showing the page behind each link that has a
// label. An address on its own keeps its preview.
func hidePreviews(text string) string {
	return labelledLink.ReplaceAllStringFunc(text, func(found string) string {
		link := labelledLink.FindStringSubmatch(found)
		if link[1] == "" {
			return found
		}

		return link[1] + "<" + link[2] + ">)"
	})
}

func textMessages(text string) []api.MessageCreate {
	parts := split(hidePreviews(text), maxText)
	messages := make([]api.MessageCreate, 0, len(parts))

	for _, part := range parts {
		messages = append(messages, api.MessageCreate{Content: part})
	}

	return messages
}

func imageMessages(img messaging.Image) []api.MessageCreate {
	_, extension, _ := strings.Cut(img.MIME, "/")

	return fileMessages(messaging.File{Name: "image." + extension, Data: img.Data, Caption: img.Caption})
}

// fileMessages puts the file in the first message, with as much of the caption
// as fits.
func fileMessages(file messaging.File) []api.MessageCreate {
	messages := textMessages(file.Caption)
	if len(messages) == 0 {
		messages = make([]api.MessageCreate, 1)
	}

	messages[0].Files = []*api.File{api.NewFile(file.Name, "", bytes.NewReader(file.Data))}

	return messages
}

func stickerMessages(sticker messaging.Sticker) []api.MessageCreate {
	return []api.MessageCreate{{
		Files: []*api.File{api.NewFile("sticker.webp", "", bytes.NewReader(sticker.Data))},
	}}
}

// pollMessages ends the poll after a week, because Discord takes none without an
// end.
func pollMessages(poll messaging.Poll) []api.MessageCreate {
	const week = 7 * 24

	asked := api.NewPollCreate(poll.Question).WithDuration(week).WithAllowMultiselect(poll.Several)
	for _, option := range poll.Options {
		asked = asked.AddAnswer(option, nil)
	}

	return []api.MessageCreate{{Poll: &asked}}
}

func audioMessages(audio messaging.Audio) []api.MessageCreate {
	name := "audio."
	if audio.VoiceNote {
		name = "voice-message."
	}

	return []api.MessageCreate{{
		Files: []*api.File{api.NewFile(name+audio.Extension(), "", bytes.NewReader(audio.Data))},
	}}
}

// ShowTyping shows for 10 seconds that the bot is writing.
func (c *Client) ShowTyping(ctx context.Context, chat messaging.Address) error {
	disgo, err := c.connected()
	if err != nil {
		return err
	}

	channel, err := parseID(chat)
	if err != nil {
		return err
	}

	err = disgo.Rest.SendTyping(channel, rest.WithCtx(ctx))
	if err != nil {
		return fmt.Errorf("show typing in %s: %w", chat, err)
	}

	return nil
}

// DeleteMessage needs Manage Messages for a message of another member.
func (c *Client) DeleteMessage(ctx context.Context, msg messaging.Message) error {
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

	err = disgo.Rest.DeleteMessage(channel, message, rest.WithCtx(ctx))
	if err != nil {
		return fmt.Errorf("delete message %s: %w", msg.ID, err)
	}

	return nil
}

// React replaces the bot's reaction. Discord keeps every reaction a user adds,
// so the client removes the one it set before.
func (c *Client) React(ctx context.Context, msg messaging.Message, emoji string) error {
	if asked := c.interactions.get(msg.ID); asked != nil {
		return c.mark(ctx, asked, emoji)
	}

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

func (c *Client) Download(ctx context.Context, media *messaging.Media) ([]byte, error) {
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

// send returns the messages it created, also when a later one failed.
func (c *Client) send(
	ctx context.Context, recipient messaging.Address, messages []api.MessageCreate,
) ([]*api.Message, error) {
	disgo, err := c.connected()
	if err != nil {
		return nil, err
	}

	channel, err := parseID(recipient)
	if err != nil {
		return nil, err
	}

	sent := make([]*api.Message, 0, len(messages))

	for i := range messages {
		messages[i].AllowedMentions = pingUsers()

		message, err := disgo.Rest.CreateMessage(channel, messages[i], rest.WithCtx(ctx))
		if rest.IsJSONErrorCode(err, rest.JSONErrorCodeCannotSendMessagesToThisUser) {
			return sent, messaging.Refuse(
				"I can't write to you in private. Allow direct messages from members of this server.")
		}

		if err != nil {
			return sent, fmt.Errorf("create message: %w", err)
		}

		sent = append(sent, message)
	}

	return sent, nil
}

// pingUsers keeps a message from pinging a role or everyone, because the bots
// repeat what users typed.
func pingUsers() *api.AllowedMentions {
	return &api.AllowedMentions{Parse: []api.AllowedMentionType{api.AllowedMentionTypeUsers}}
}

// connected returns disgo's client of the running session.
func (c *Client) connected() (*disgobot.Client, error) {
	running, err := c.running()
	if err != nil {
		return nil, err
	}

	return running.client, nil
}

func (c *Client) running() (*session, error) {
	running := c.session.Load()
	if running == nil {
		return nil, ErrNotConnected
	}

	return running, nil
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
