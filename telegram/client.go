// Package telegram connects a bot to Telegram as a bot user. It is the only
// package that imports the Telegram library.
package telegram

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/risinghq/botkit/messaging"
)

const (
	// maxText and maxCaption are the most characters of a message and of an
	// image's caption.
	maxText    = 4096
	maxCaption = 1024

	// maxDownload is the largest file Telegram gives a bot.
	maxDownload = 20 << 20

	// pollTime is how long Telegram holds a request for updates open. It is
	// shorter than httpTimeout, which would cut the request.
	pollTime    = 50 * time.Second
	httpTimeout = time.Minute

	// longestWait is the longest pause Telegram can ask for before a message is
	// given up.
	longestWait = time.Minute
)

var (
	// ErrNotConnected is returned for a request made without a session.
	ErrNotConnected = errors.New("not connected to Telegram")

	// ErrForeignMedia is returned by Download for media of another service.
	ErrForeignMedia = errors.New("media does not come from Telegram")

	// ErrDownload is wrapped by the error for a file Telegram does not give.
	ErrDownload = errors.New("download from Telegram")

	// ErrNoText is returned for a text message without text.
	ErrNoText = errors.New("a message needs text")
)

var (
	_ messaging.Transport   = (*Client)(nil)
	_ messaging.Self        = (*Client)(nil)
	_ messaging.Identified  = (*Client)(nil)
	_ messaging.CommandMenu = (*Client)(nil)
	_ messaging.Asker       = (*Client)(nil)
	_ messaging.Community   = (*Client)(nil)
	_ messaging.TimeOuts    = (*Client)(nil)
	_ messaging.Invites     = (*Client)(nil)
	_ messaging.Stickers    = (*Client)(nil)
	_ messaging.AudioSender = (*Client)(nil)
	_ messaging.FileSender  = (*Client)(nil)
	_ messaging.Polls       = (*Client)(nil)
	_ messaging.Typist      = (*Client)(nil)
)

// Client is one bot user on Telegram.
type Client struct {
	token  string
	log    *slog.Logger
	names  *names
	groups *groups
	http   *http.Client
	server string

	// mu orders Connect and Disconnect, and guards offered.
	mu      sync.Mutex
	offered []messaging.CommandSpec

	// session is nil while disconnected. It is read without mu.
	session atomic.Pointer[session]
}

// New returns a client for the bot that token belongs to. It keeps the
// usernames it sees, and the new IDs of groups, in database.
func New(ctx context.Context, token string, database *sql.DB, log *slog.Logger) (*Client, error) {
	queries, err := openTables(ctx, database)
	if err != nil {
		return nil, err
	}

	upgraded, err := openGroups(ctx, queries)
	if err != nil {
		return nil, err
	}

	return &Client{
		token:  token,
		log:    log,
		names:  &names{queries: queries, known: map[int64]string{}},
		groups: upgraded,
		http:   &http.Client{Timeout: httpTimeout},
		server: "https://api.telegram.org",
	}, nil
}

// Connect starts receiving events. It returns once Telegram accepted the token.
func (c *Client) Connect(ctx context.Context, handle func(messaging.Event)) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token == "" {
		return &messaging.SessionEndedError{
			Reason: messaging.NotPaired,
			Remedy: "no Telegram bot is configured; set " + KeyToken + " to the bot's token",
		}
	}

	if c.session.Load() != nil {
		return messaging.ErrAlreadyConnected
	}

	opened, err := c.open(ctx, handle)
	if err != nil {
		return err
	}

	c.session.Store(opened)
	opened.start()

	return nil
}

// Disconnect stops receiving events. No event arrives after it returns.
func (c *Client) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if running := c.session.Swap(nil); running != nil {
		running.close()
	}
}

// SelfAddress returns the bot's own address, or "" while disconnected.
func (c *Client) SelfAddress() messaging.Address {
	running := c.session.Load()
	if running == nil {
		return ""
	}

	return address(running.me.ID)
}

// Accounts returns the bot user.
func (c *Client) Accounts() []messaging.Account {
	account := messaging.Account{Service: serviceName}

	if running := c.session.Load(); running != nil {
		account.Name, account.Handle = running.me.FirstName, "@"+running.me.Username
		account.Connected = running.isUp()
	}

	return []messaging.Account{account}
}

// SendText sends text as Markdown, in as many messages as it needs.
func (c *Client) SendText(ctx context.Context, recipient messaging.Address, text string) (messaging.Sent, error) {
	return c.sendText(ctx, recipient, text, nil)
}

// AskText sends question to the chat of msg. In a group it opens a reply in the
// app of the sender of msg, because Telegram shows a bot there only the messages
// that reply to it, unless the bot is an admin or may read everything.
func (c *Client) AskText(ctx context.Context, msg messaging.Message, question string) (messaging.Sent, error) {
	if !msg.Group {
		return c.SendText(ctx, msg.Chat, question)
	}

	asked, err := strconv.Atoi(msg.ID)
	if err != nil {
		return messaging.Sent{Chat: msg.Chat}, fmt.Errorf("ask about message %q: %w", msg.ID, err)
	}

	return c.sendText(ctx, msg.Chat, question, func(last *telegram.SendMessageParams) {
		// Selective means only whoever wrote the message that this one replies to.
		last.ReplyMarkup = &models.ForceReply{ForceReply: true, Selective: true}
		last.ReplyParameters = &models.ReplyParameters{MessageID: asked, AllowSendingWithoutReply: true}
	})
}

// EditText replaces the text of what was sent. It deletes messages the new text
// no longer needs, and sends the ones it needs more.
func (c *Client) EditText(ctx context.Context, sent messaging.Sent, text string) (messaging.Sent, error) {
	edited := messaging.Sent{Chat: sent.Chat}

	parts := split(c.slashed(text), maxText)
	if len(parts) == 0 {
		return sent, fmt.Errorf("edit a message in %s: %w", sent.Chat, ErrNoText)
	}

	dest, api, err := c.reach(sent.Chat)
	if err != nil {
		return sent, err
	}

	for index, old := range sent.IDs {
		message, err := strconv.Atoi(old)
		if err != nil {
			return sent, fmt.Errorf("edit message %q: %w", old, err)
		}

		if index < len(parts) {
			err = edit(ctx, api, dest, message, parts[index])
		} else {
			_, err = retry(ctx, func() (bool, error) {
				return api.DeleteMessage(ctx, &telegram.DeleteMessageParams{ChatID: dest.chat, MessageID: message})
			})
		}

		if err != nil {
			edited.IDs = append(edited.IDs, sent.IDs[index:]...)

			return edited, fmt.Errorf("edit message %s in %s: %w", old, sent.Chat, err)
		}

		if index < len(parts) {
			edited.IDs = append(edited.IDs, old)
		}
	}

	if len(parts) > len(sent.IDs) {
		err = c.sendParts(ctx, &edited, parts[len(sent.IDs):], nil)
		if err != nil {
			return edited, fmt.Errorf("send the rest of an edit to %s: %w", sent.Chat, err)
		}
	}

	return edited, nil
}

func edit(ctx context.Context, api *telegram.Bot, dest place, message int, text string) error {
	_, err := retry(ctx, func() (*models.Message, error) {
		return api.EditMessageText(ctx, &telegram.EditMessageTextParams{
			ChatID: dest.chat, MessageID: message, Text: format(text), ParseMode: models.ParseModeHTML,
		})
	})
	// Telegram refuses an edit that changes nothing.
	if err != nil && strings.Contains(err.Error(), "message is not modified") {
		return nil
	}

	return err
}

// SendImage sends an image, and the part of a caption that does not fit under
// it as text.
func (c *Client) SendImage(ctx context.Context, recipient messaging.Address, image messaging.Image) error {
	dest, api, err := c.reach(recipient)
	if err != nil {
		return err
	}

	caption, rest := c.caption(image.Caption)

	_, err = retry(ctx, func() (*models.Message, error) {
		return api.SendPhoto(ctx, &telegram.SendPhotoParams{
			ChatID: dest.chat, MessageThreadID: dest.topic, Photo: upload("image", image.MIME, image.Data),
			Caption: caption, ParseMode: models.ParseModeHTML,
		})
	})
	// A photo has a largest size and a longest side. A file has neither.
	if errors.Is(err, telegram.ErrorBadRequest) && strings.Contains(err.Error(), "PHOTO_") {
		_, err = retry(ctx, func() (*models.Message, error) {
			return api.SendDocument(ctx, &telegram.SendDocumentParams{
				ChatID: dest.chat, MessageThreadID: dest.topic, Document: upload("image", image.MIME, image.Data),
				Caption: caption, ParseMode: models.ParseModeHTML,
			})
		})
	}

	if err != nil {
		return fmt.Errorf("send image to %s: %w", recipient, err)
	}

	return c.sendRest(ctx, recipient, rest)
}

// Limits are those of the Bot API.
func (*Client) Limits() messaging.Limits {
	return messaging.Limits{File: 50 << 20, PollOptions: 12, PollQuestion: 300, PollOption: 100} //nolint:mnd // The fields name them.
}

// SendFile sends a video or a document, and the part of a caption that does not
// fit under it as text.
func (c *Client) SendFile(ctx context.Context, recipient messaging.Address, file messaging.File) error {
	dest, api, err := c.reach(recipient)
	if err != nil {
		return err
	}

	caption, rest := c.caption(file.Caption)

	_, err = retry(ctx, func() (*models.Message, error) {
		data := &models.InputFileUpload{Filename: file.Name, Data: bytes.NewReader(file.Data)}

		if file.Plays() {
			video := &telegram.SendVideoParams{
				ChatID: dest.chat, MessageThreadID: dest.topic, Video: data,
				Caption: caption, ParseMode: models.ParseModeHTML, SupportsStreaming: true,
			}
			show(video, file.Video)

			return api.SendVideo(ctx, video)
		}

		return api.SendDocument(ctx, &telegram.SendDocumentParams{
			ChatID: dest.chat, MessageThreadID: dest.topic, Document: data,
			Caption: caption, ParseMode: models.ParseModeHTML,
		})
	})
	if err != nil {
		return fmt.Errorf("send file to %s: %w", recipient, err)
	}

	return c.sendRest(ctx, recipient, rest)
}

// show adds what readers see of a video before they download it.
func show(params *telegram.SendVideoParams, video *messaging.Video) {
	if video == nil {
		return
	}

	params.Duration, params.Width, params.Height = int(video.Seconds), int(video.Width), int(video.Height)

	if video.Cover != nil {
		params.Thumbnail = upload("cover", "image/jpeg", video.Cover)
	}
}

// SendSticker sends a WebP sticker.
func (c *Client) SendSticker(ctx context.Context, recipient messaging.Address, sticker messaging.Sticker) error {
	dest, api, err := c.reach(recipient)
	if err != nil {
		return err
	}

	_, err = retry(ctx, func() (*models.Message, error) {
		return api.SendSticker(ctx, &telegram.SendStickerParams{
			ChatID: dest.chat, MessageThreadID: dest.topic, Sticker: upload("sticker", "image/webp", sticker.Data),
		})
	})
	if err != nil {
		return fmt.Errorf("send sticker to %s: %w", recipient, err)
	}

	return nil
}

// SendPoll sends a poll that shows who voted, as the polls of other services do.
func (c *Client) SendPoll(ctx context.Context, recipient messaging.Address, poll messaging.Poll) error {
	dest, api, err := c.reach(recipient)
	if err != nil {
		return err
	}

	options := make([]models.InputPollOption, 0, len(poll.Options))
	for _, option := range poll.Options {
		options = append(options, models.InputPollOption{Text: option})
	}

	_, err = retry(ctx, func() (*models.Message, error) {
		return api.SendPoll(ctx, &telegram.SendPollParams{
			ChatID: dest.chat, MessageThreadID: dest.topic, Question: poll.Question, Options: options,
			IsAnonymous: new(false), AllowsMultipleAnswers: poll.Several,
		})
	})
	if err != nil {
		return fmt.Errorf("send poll to %s: %w", recipient, err)
	}

	return nil
}

// SendAudio sends a voice note, or a file for the music player.
func (c *Client) SendAudio(ctx context.Context, recipient messaging.Address, audio messaging.Audio) error {
	dest, api, err := c.reach(recipient)
	if err != nil {
		return err
	}

	_, err = retry(ctx, func() (*models.Message, error) {
		file := &models.InputFileUpload{Filename: "audio." + audio.Extension(), Data: bytes.NewReader(audio.Data)}

		if audio.VoiceNote {
			return api.SendVoice(ctx, &telegram.SendVoiceParams{
				ChatID: dest.chat, MessageThreadID: dest.topic, Voice: file, Duration: int(audio.Seconds),
			})
		}

		return api.SendAudio(ctx, &telegram.SendAudioParams{
			ChatID: dest.chat, MessageThreadID: dest.topic, Audio: file, Duration: int(audio.Seconds),
		})
	})
	if err != nil {
		return fmt.Errorf("send audio to %s: %w", recipient, err)
	}

	return nil
}

// ShowTyping shows for 5 seconds that the bot is writing.
func (c *Client) ShowTyping(ctx context.Context, chat messaging.Address) error {
	dest, api, err := c.reach(chat)
	if err != nil {
		return err
	}

	_, err = api.SendChatAction(ctx, &telegram.SendChatActionParams{
		ChatID: dest.chat, MessageThreadID: dest.topic, Action: models.ChatActionTyping,
	})
	if err != nil {
		return fmt.Errorf("show typing in %s: %w", chat, err)
	}

	return nil
}

// reactions replaces emoji that Telegram does not take as a reaction. It takes
// about 70, and refuses the rest.
var reactions = map[string]string{ //nolint:gochecknoglobals // a constant table
	"✅":  "👍",
	"❌":  "👎",
	"🚫":  "👎",
	"⏳":  "👀",
	"⚠️": "🤔",
	"👋":  "🤗",
	"❤️": "❤",
}

// DeleteMessage needs the bot to be an admin who can delete messages, for one
// of another member.
func (c *Client) DeleteMessage(ctx context.Context, msg messaging.Message) error {
	dest, api, err := c.reach(msg.Chat)
	if err != nil {
		return err
	}

	message, err := strconv.Atoi(msg.ID)
	if err != nil {
		return fmt.Errorf("delete message %q: %w", msg.ID, err)
	}

	_, err = retry(ctx, func() (bool, error) {
		return api.DeleteMessage(ctx, &telegram.DeleteMessageParams{ChatID: dest.chat, MessageID: message})
	})
	if err != nil {
		return fmt.Errorf("delete message %s: %w", msg.ID, err)
	}

	return nil
}

// React sets the bot's reaction to msg, in place of the one it had. An empty
// emoji removes it.
func (c *Client) React(ctx context.Context, msg messaging.Message, emoji string) error {
	dest, api, err := c.reach(msg.Chat)
	if err != nil {
		return err
	}

	if strings.HasPrefix(msg.ID, pressPrefix) {
		return c.answerPress(ctx, msg.Chat, msg.ID, emoji)
	}

	message, err := strconv.Atoi(msg.ID)
	if err != nil {
		return fmt.Errorf("react to message %q: %w", msg.ID, err)
	}

	if known, ok := reactions[emoji]; ok {
		emoji = known
	}

	reaction := []models.ReactionType{}
	if emoji != "" {
		reaction = append(reaction, models.ReactionType{
			Type:              models.ReactionTypeTypeEmoji,
			ReactionTypeEmoji: &models.ReactionTypeEmoji{Type: models.ReactionTypeTypeEmoji, Emoji: emoji},
		})
	}

	_, err = retry(ctx, func() (bool, error) {
		return api.SetMessageReaction(ctx, &telegram.SetMessageReactionParams{
			ChatID: dest.chat, MessageID: message, Reaction: reaction,
		})
	})
	if err != nil {
		return fmt.Errorf("react with %s in %s: %w", emoji, msg.Chat, err)
	}

	return nil
}

// Download returns the content of media that came with a message.
func (c *Client) Download(ctx context.Context, media *messaging.Media) ([]byte, error) {
	attached, ok := media.Raw.(file)
	if !ok {
		return nil, ErrForeignMedia
	}

	if attached.size > maxDownload {
		return nil, fmt.Errorf("%w: the file has %d bytes, and a bot gets up to %d",
			ErrDownload, attached.size, maxDownload)
	}

	running := c.session.Load()
	if running == nil {
		return nil, ErrNotConnected
	}

	found, err := retry(ctx, func() (*models.File, error) {
		return running.api.GetFile(ctx, &telegram.GetFileParams{FileID: attached.id})
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, running.api.FileDownloadLink(found), http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, withoutURL(err))
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, withoutURL(err))
	}

	defer response.Body.Close() //nolint:errcheck // a body that was only read has nothing to lose.

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %s", ErrDownload, response.Status)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDownload, err)
	}

	if len(data) > maxDownload {
		return nil, fmt.Errorf("%w: the file has more than %d bytes", ErrDownload, maxDownload)
	}

	return data, nil
}

// sendText sends text in as many messages as it needs. finish, when set, changes
// the last one.
func (c *Client) sendText(
	ctx context.Context, recipient messaging.Address, text string, finish func(last *telegram.SendMessageParams),
) (messaging.Sent, error) {
	sent := messaging.Sent{Chat: recipient}

	parts := split(c.slashed(text), maxText)
	if len(parts) == 0 {
		return sent, fmt.Errorf("send text to %s: %w", recipient, ErrNoText)
	}

	err := c.sendParts(ctx, &sent, parts, finish)
	if err != nil {
		return sent, fmt.Errorf("send text to %s: %w", recipient, err)
	}

	return sent, nil
}

// slashed writes the commands in text the way people type them on Telegram.
func (c *Client) slashed(text string) string {
	running := c.session.Load()
	if running == nil {
		return text
	}

	return running.menu.slashes.Replace(text)
}

// caption returns what fits under a file, formatted, and the parts that do not.
func (c *Client) caption(text string) (caption string, rest []string) {
	parts := split(c.slashed(text), maxCaption)
	if len(parts) == 0 {
		return "", nil
	}

	return format(parts[0]), parts[1:]
}

func (c *Client) sendRest(ctx context.Context, recipient messaging.Address, rest []string) error {
	err := c.sendParts(ctx, &messaging.Sent{Chat: recipient}, rest, nil)
	if err != nil {
		return fmt.Errorf("send the rest of a caption to %s: %w", recipient, err)
	}

	return nil
}

// sendParts sends each part to the chat of sent, and adds its ID. finish, when
// set, changes the last one.
func (c *Client) sendParts(
	ctx context.Context, sent *messaging.Sent, parts []string, finish func(last *telegram.SendMessageParams),
) error {
	dest, api, err := c.reach(sent.Chat)
	if err != nil {
		return err
	}

	for index, part := range parts {
		params := &telegram.SendMessageParams{
			ChatID: dest.chat, MessageThreadID: dest.topic, Text: format(part), ParseMode: models.ParseModeHTML,
		}
		if finish != nil && index == len(parts)-1 {
			finish(params)
		}

		message, err := retry(ctx, func() (*models.Message, error) { return api.SendMessage(ctx, params) })
		// The ID of a person's chat is positive, that of a group negative.
		if errors.Is(err, telegram.ErrorForbidden) && dest.chat > 0 {
			return messaging.Refuse("I can't write to you in private. Open a chat with me and press Start.")
		}

		if err != nil {
			return err
		}

		sent.IDs = append(sent.IDs, strconv.Itoa(message.ID))
	}

	return nil
}

// reach returns where addr is and the session's API.
func (c *Client) reach(addr messaging.Address) (place, *telegram.Bot, error) {
	dest, err := c.groups.find(addr)
	if err != nil {
		return place{}, nil, err
	}

	running := c.session.Load()
	if running == nil {
		return place{}, nil, ErrNotConnected
	}

	return dest, running.api, nil
}

// upload names the file after its type, which Telegram reads from the name.
func upload(name, mime string, data []byte) *models.InputFileUpload {
	_, extension, _ := strings.Cut(mime, "/")
	extension, _, _ = strings.Cut(extension, ";")

	return &models.InputFileUpload{Filename: name + "." + extension, Data: bytes.NewReader(data)}
}

// retry runs request again after the pause Telegram asks for when a bot sends
// too much. A request builds its own files, because each run reads them.
func retry[T any](ctx context.Context, request func() (T, error)) (T, error) { //nolint:ireturn // T is the caller's own type.
	for {
		result, err := request()

		limited, ok := errors.AsType[*telegram.TooManyRequestsError](err)
		if !ok {
			return result, err
		}

		pause := time.Duration(limited.RetryAfter) * time.Second
		if pause > longestWait {
			return result, err
		}

		select {
		case <-ctx.Done():
			return result, fmt.Errorf("%w while waiting: %w", ctx.Err(), err)
		case <-time.After(pause):
		}
	}
}

// withoutURL drops the address from a failed request's error. It holds the
// bot's token.
func withoutURL(err error) error {
	if failed, ok := errors.AsType[*url.Error](err); ok {
		return failed.Err
	}

	return err
}
