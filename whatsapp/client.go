// Package whatsapp lets a bot run on WhatsApp, as a linked device of an account.
// A bot lists Platform. The package implements messaging.Transport over
// whatsmeow, and it is the only one that imports it.
package whatsapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/risinghq/botkit/messaging"
)

// ErrForeignMedia is returned by Download for media another Transport produced.
var ErrForeignMedia = errors.New("media did not come from this client")

const (
	stickerDimension = 512
	stickerMIME      = "image/webp"
)

var (
	_ messaging.Transport   = (*Client)(nil)
	_ messaging.Stickers    = (*Client)(nil)
	_ messaging.AudioSender = (*Client)(nil)
	_ messaging.FileSender  = (*Client)(nil)
	_ messaging.Polls       = (*Client)(nil)
	_ messaging.Self        = (*Client)(nil)
	_ messaging.Identified  = (*Client)(nil)
	_ messaging.Notifier    = (*Client)(nil)
	_ messaging.ReadMarker  = (*Client)(nil)
)

// Client is a WhatsApp session whose keys live in the bot's SQLite database.
type Client struct {
	wa *whatsmeow.Client
	// dial opens wa's socket. Tests replace it so nothing leaves the process.
	dial func(ctx context.Context) error
	// groups reads and changes groups through wa. Tests replace it for the same
	// reason.
	groups groups
	places places
	roster roster
	// newsletters reads channels through wa. Tests replace it too.
	newsletters newsletters
	// channels holds the invite codes of the channels the bot may post in.
	channels []string
	made     made
	// lids is the store's LID-to-phone map. A device only references it once
	// paired, so the client keeps its own handle.
	lids store.LIDStore
	log  *slog.Logger
	// pushName is what people see over the bot's messages. whatsmeow changes its
	// own copy without a lock.
	pushName atomic.Pointer[string]

	mu      sync.Mutex
	session *session
}

// session is one Connect's event handler and the context whatsmeow's loops
// and the handler's store lookups run under.
type session struct {
	handlerID uint32
	cancel    context.CancelFunc
}

// Open loads the session stored in database, creating whatsmeow's tables on
// first use. It does not connect. log receives whatsmeow's own logs.
func Open(ctx context.Context, database *sql.DB, log *slog.Logger) (*Client, error) {
	// "sqlite3" names whatsmeow's SQL dialect, not the database/sql driver.
	container := sqlstore.NewWithDB(database, "sqlite3", waLogger{log: log, module: "Database"})

	err := container.Upgrade(ctx)
	if err != nil {
		return nil, fmt.Errorf("upgrade whatsapp store: %w", err)
	}

	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, fmt.Errorf("load whatsapp device: %w", err)
	}

	created, err := openMade(ctx, database)
	if err != nil {
		return nil, err
	}

	nameDevice()

	client := whatsmeow.NewClient(device, waLogger{log: log, module: "Client"})

	opened := &Client{
		wa:          client,
		dial:        client.ConnectContext,
		groups:      server{client},
		newsletters: server{client},
		made:        created,
		lids:        container.LIDMap,
		log:         log,
	}

	name := device.PushName
	opened.pushName.Store(&name)

	return opened, nil
}

func (c *Client) Connect(ctx context.Context, handle func(messaging.Event)) error {
	if c.wa.Store.ID == nil {
		return &messaging.SessionEndedError{
			Reason: messaging.NotPaired,
			Remedy: "no WhatsApp account is linked; run the pair command",
		}
	}

	// Held through the dial so a Disconnect cannot interleave with it.
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.session != nil {
		return messaging.ErrAlreadyConnected
	}

	sessionCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.session = &session{handlerID: c.wa.AddEventHandler(c.receiver(sessionCtx, handle)), cancel: cancel}

	stopDial := context.AfterFunc(ctx, cancel)
	err := c.dial(sessionCtx)

	if !stopDial() && err == nil {
		// ctx ended as the dial finished and has already cancelled the session.
		err = ctx.Err()
	}

	if err != nil {
		c.endLocked()

		return fmt.Errorf("connect to whatsapp: %w", err)
	}

	return nil
}

func (c *Client) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.endLocked()
}

func (c *Client) OwnAddress() messaging.Address {
	own := c.wa.Store.GetJID()
	if own.IsEmpty() {
		return ""
	}

	return messaging.Address(own.ToNonAD().String())
}

// SelfAddress reports the bot's own WhatsApp address.
func (c *Client) SelfAddress() messaging.Address { return c.OwnAddress() }

// Accounts returns the linked account.
func (c *Client) Accounts() []messaging.Account {
	account := messaging.Account{Service: serviceName, Connected: c.wa.IsLoggedIn()}

	if name := c.pushName.Load(); name != nil {
		account.Name = *name
	}

	if own := c.wa.Store.GetJID(); !own.IsEmpty() {
		account.Handle = "+" + own.User
	}

	return []messaging.Account{account}
}

func (c *Client) SendText(
	ctx context.Context, recipient messaging.Address, text string,
) (messaging.Sent, error) {
	return c.sendText(ctx, recipient, text)
}

// NotifyText implements messaging.Notifier.
func (c *Client) NotifyText(ctx context.Context, msg messaging.Message, text string) (messaging.Sent, error) {
	sender, err := parseJID(msg.Sender)
	if err != nil {
		return messaging.Sent{}, err
	}

	return c.sendText(ctx, msg.Chat, text, sender)
}

// MarkRead implements messaging.ReadMarker.
func (c *Client) MarkRead(ctx context.Context, msg messaging.Message) error {
	sender, err := parseJID(msg.Sender)
	if err != nil {
		return err
	}

	chat, err := parseJID(msg.Chat)
	if err != nil {
		return err
	}

	chat, err = c.chatOnWhatsApp(ctx, chat)
	if err != nil {
		return err
	}

	err = c.wa.MarkRead(ctx, []types.MessageID{msg.ID}, time.Now(), chat, sender)
	if err != nil {
		return fmt.Errorf("send a read receipt: %w", err)
	}

	return nil
}

// EditText replaces the text of sent. WhatsApp drops an edit that arrives more
// than whatsmeow.EditWindow after the message.
func (c *Client) EditText(ctx context.Context, sent messaging.Sent, text string) (messaging.Sent, error) {
	jid, err := parseJID(sent.Chat)
	if err != nil {
		return sent, err
	}

	chat, err := c.chatOnWhatsApp(ctx, jid)
	if err != nil {
		return sent, err
	}

	for _, id := range sent.IDs {
		_, err = c.wa.SendMessage(ctx, jid, c.wa.BuildEdit(chat, id, c.textMessage(ctx, jid, text)))
		if err != nil {
			return sent, fmt.Errorf("edit message %s: %w", id, err)
		}
	}

	return sent, nil
}

func (c *Client) SendImage(ctx context.Context, recipient messaging.Address, img messaging.Image) error {
	jid, err := parseJID(recipient)
	if err != nil {
		return err
	}

	// A channel takes unencrypted media, which needs another upload.
	if jid.Server == types.NewsletterServer {
		return errImageInChannel
	}

	uploaded, err := c.wa.Upload(ctx, img.Data, whatsmeow.MediaImage)
	if err != nil {
		return fmt.Errorf("upload image for %s: %w", recipient, err)
	}

	msg := &waE2E.ImageMessage{
		Mimetype:      new(img.MIME),
		URL:           &uploaded.URL,
		DirectPath:    &uploaded.DirectPath,
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    new(uint64(len(img.Data))),
	}
	if img.Caption != "" {
		msg.Caption = new(format(img.Caption))
	}

	_, err = c.wa.SendMessage(ctx, jid, &waE2E.Message{ImageMessage: msg})
	if err != nil {
		return fmt.Errorf("send image to %s: %w", recipient, err)
	}

	return nil
}

func (c *Client) SendSticker(ctx context.Context, recipient messaging.Address, sticker messaging.Sticker) error {
	jid, err := parseJID(recipient)
	if err != nil {
		return err
	}

	if jid.Server == types.NewsletterServer {
		return errStickerInChannel
	}

	uploaded, err := c.wa.Upload(ctx, sticker.Data, whatsmeow.MediaImage)
	if err != nil {
		return fmt.Errorf("upload sticker for %s: %w", recipient, err)
	}

	picture := &waE2E.StickerMessage{
		Mimetype:      new(stickerMIME),
		URL:           &uploaded.URL,
		DirectPath:    &uploaded.DirectPath,
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    new(uint64(len(sticker.Data))),
		Width:         new(uint32(stickerDimension)),
		Height:        new(uint32(stickerDimension)),
		IsAnimated:    new(sticker.Animated),
	}

	msg := &waE2E.Message{StickerMessage: picture}

	if sticker.Sound != nil {
		sound, err := c.uploadAudio(ctx, recipient, *sticker.Sound)
		if err != nil {
			return err
		}

		msg = withSound(picture, sound)
	}

	_, err = c.wa.SendMessage(ctx, jid, msg)
	if err != nil {
		return fmt.Errorf("send sticker to %s: %w", recipient, err)
	}

	return nil
}

// withSound is the message of a sticker that plays sound. WhatsApp reads the sound
// only inside an AudioStickerMessage.
func withSound(picture *waE2E.StickerMessage, sound *waE2E.AudioMessage) *waE2E.Message {
	picture.Audio = &waE2E.StickerMessage_AudioMessage{AudioMessage: sound}

	return &waE2E.Message{AudioStickerMessage: &waE2E.FutureProofMessage{
		Message: &waE2E.Message{StickerMessage: picture},
	}}
}

func (c *Client) SendAudio(ctx context.Context, recipient messaging.Address, audio messaging.Audio) error {
	jid, err := parseJID(recipient)
	if err != nil {
		return err
	}

	if jid.Server == types.NewsletterServer {
		return errAudioInChannel
	}

	msg, err := c.uploadAudio(ctx, recipient, audio)
	if err != nil {
		return err
	}

	_, err = c.wa.SendMessage(ctx, jid, &waE2E.Message{AudioMessage: msg})
	if err != nil {
		return fmt.Errorf("send audio to %s: %w", recipient, err)
	}

	return nil
}

// Limits are those of the WhatsApp apps. A document may be larger, but the library
// holds the whole file in memory.
func (*Client) Limits() messaging.Limits {
	return messaging.Limits{File: 64 << 20, PollOptions: 12, PollQuestion: 255, PollOption: 100} //nolint:mnd // The fields name them.
}

// SendFile sends a video or a document.
func (c *Client) SendFile(ctx context.Context, recipient messaging.Address, file messaging.File) error {
	jid, err := parseJID(recipient)
	if err != nil {
		return err
	}

	if jid.Server == types.NewsletterServer {
		return errFileInChannel
	}

	kind := whatsmeow.MediaDocument
	if file.Plays() {
		kind = whatsmeow.MediaVideo
	}

	uploaded, err := c.wa.Upload(ctx, file.Data, kind)
	if err != nil {
		return fmt.Errorf("upload file for %s: %w", recipient, err)
	}

	_, err = c.wa.SendMessage(ctx, jid, fileMessage(file, &uploaded))
	if err != nil {
		return fmt.Errorf("send file to %s: %w", recipient, err)
	}

	return nil
}

func fileMessage(file messaging.File, uploaded *whatsmeow.UploadResponse) *waE2E.Message {
	var caption *string
	if file.Caption != "" {
		caption = new(format(file.Caption))
	}

	if file.Plays() {
		video := &waE2E.VideoMessage{
			Mimetype:      new(file.MIME),
			Caption:       caption,
			URL:           &uploaded.URL,
			DirectPath:    &uploaded.DirectPath,
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    new(uint64(len(file.Data))),
		}

		if shown := file.Video; shown != nil {
			video.Seconds, video.Width, video.Height = &shown.Seconds, &shown.Width, &shown.Height
			video.JPEGThumbnail = shown.Cover
		}

		return &waE2E.Message{VideoMessage: video}
	}

	document := &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
		Mimetype:      new(file.MIME),
		FileName:      new(file.Name),
		Title:         new(file.Name),
		Caption:       caption,
		URL:           &uploaded.URL,
		DirectPath:    &uploaded.DirectPath,
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    new(uint64(len(file.Data))),
	}}
	if caption == nil {
		return document
	}

	// WhatsApp shows the caption of a document only in this wrapper.
	return &waE2E.Message{DocumentWithCaptionMessage: &waE2E.FutureProofMessage{Message: document}}
}

// SendPoll sends a poll of WhatsApp.
func (c *Client) SendPoll(ctx context.Context, recipient messaging.Address, poll messaging.Poll) error {
	jid, err := parseJID(recipient)
	if err != nil {
		return err
	}

	choices := 1
	if poll.Several {
		choices = len(poll.Options)
	}

	_, err = c.wa.SendMessage(ctx, jid, c.wa.BuildPollCreation(poll.Question, poll.Options, choices))
	if err != nil {
		return fmt.Errorf("send poll to %s: %w", recipient, err)
	}

	return nil
}

func (c *Client) React(ctx context.Context, msg messaging.Message, emoji string) error {
	chat, err := parseJID(msg.Chat)
	if err != nil {
		return err
	}

	sender, err := parseJID(msg.Sender)
	if err != nil {
		return err
	}

	chat, err = c.chatOnWhatsApp(ctx, chat)
	if err != nil {
		return err
	}

	_, err = c.wa.SendMessage(ctx, chat, c.wa.BuildReaction(chat, sender, msg.ID, emoji))
	if err != nil {
		return fmt.Errorf("react to %s in %s: %w", msg.ID, msg.Chat, err)
	}

	return nil
}

// DeleteMessage needs the bot to be an admin of the group for a message of
// another member.
func (c *Client) DeleteMessage(ctx context.Context, msg messaging.Message) error {
	chat, err := parseJID(msg.Chat)
	if err != nil {
		return err
	}

	sender, err := parseJID(msg.Sender)
	if err != nil {
		return err
	}

	chat, err = c.chatOnWhatsApp(ctx, chat)
	if err != nil {
		return err
	}

	_, err = c.wa.SendMessage(ctx, chat, c.wa.BuildRevoke(chat, sender, msg.ID))
	if err != nil {
		return fmt.Errorf("delete %s in %s: %w", msg.ID, msg.Chat, err)
	}

	return nil
}

func (c *Client) Download(ctx context.Context, media *messaging.Media) ([]byte, error) {
	downloadable, ok := media.Raw.(whatsmeow.DownloadableMessage)
	if !ok {
		return nil, ErrForeignMedia
	}

	data, err := c.wa.Download(ctx, downloadable)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", media.Kind, err)
	}

	return data, nil
}

// sendText sends text, and notifies members of a group whom it does not name.
func (c *Client) sendText(
	ctx context.Context, recipient messaging.Address, text string, notified ...types.JID,
) (messaging.Sent, error) {
	jid, err := parseJID(recipient)
	if err != nil {
		return messaging.Sent{}, err
	}

	// Asked again for a scheduled post, which may be older than the setting.
	if jid.Server == types.NewsletterServer {
		err = c.checkChannel(ctx, jid)
		if err != nil {
			return messaging.Sent{}, err
		}
	}

	response, err := c.wa.SendMessage(ctx, jid, c.textMessage(ctx, jid, text, notified...))
	if err != nil {
		return messaging.Sent{}, fmt.Errorf("send text to %s: %w", recipient, err)
	}

	return messaging.Sent{Chat: recipient, IDs: []string{response.ID}}, nil
}

func (c *Client) uploadAudio(ctx context.Context, recipient messaging.Address, audio messaging.Audio) (*waE2E.AudioMessage, error) {
	uploaded, err := c.wa.Upload(ctx, audio.Data, whatsmeow.MediaAudio)
	if err != nil {
		return nil, fmt.Errorf("upload audio for %s: %w", recipient, err)
	}

	return &waE2E.AudioMessage{
		Mimetype:      new(audio.MIME),
		URL:           &uploaded.URL,
		DirectPath:    &uploaded.DirectPath,
		MediaKey:      uploaded.MediaKey,
		FileEncSHA256: uploaded.FileEncSHA256,
		FileSHA256:    uploaded.FileSHA256,
		FileLength:    new(uint64(len(audio.Data))),
		PTT:           new(audio.VoiceNote),
		Seconds:       new(audio.Seconds),
	}, nil
}

// endLocked closes the socket and ends the running session, if any. c.mu must
// be held.
func (c *Client) endLocked() {
	if c.session == nil {
		return
	}

	c.wa.Disconnect()
	c.wa.RemoveEventHandler(c.session.handlerID)
	c.session.cancel()
	c.session = nil
}

func (c *Client) receiver(ctx context.Context, handle func(messaging.Event)) func(any) {
	return func(raw any) {
		c.places.follow(raw)
		c.roster.follow(raw)

		if renamed, isName := raw.(*events.PushNameSetting); isName {
			name := renamed.Action.GetName()
			c.pushName.Store(&name)
		}

		if change, isGroup := raw.(*events.GroupInfo); isGroup {
			c.keepPromises(ctx, change)

			for _, joined := range c.joins(ctx, change) {
				handle(joined)
			}

			return
		}

		evt, ok := translate(raw, self{phone: c.wa.Store.GetJID(), lid: c.wa.Store.GetLID()})
		if !ok {
			return
		}

		if received, isMessage := evt.(messaging.MessageReceived); isMessage {
			msg := &received.Message
			msg.User = c.phoneUser(ctx, msg.User)
			msg.Account = account(msg.User)
			msg.Chat = c.phoneUser(ctx, msg.Chat)
			msg.Community = c.community(ctx, msg.Chat)

			if msg.Quoted != nil {
				msg.Quoted.User = c.phoneUser(ctx, msg.Quoted.User)
			}

			evt = received
		}

		handle(evt)
	}
}

// chatOnWhatsApp is the address WhatsApp itself gives chat. whatsmeow maps the
// recipient of a message to it, but not the chat a reaction or an edit points
// into.
func (c *Client) chatOnWhatsApp(ctx context.Context, chat types.JID) (types.JID, error) {
	if chat.Server != types.DefaultUserServer {
		return chat, nil
	}

	lid, err := c.lids.GetLIDForPN(ctx, chat)
	if err != nil {
		return types.JID{}, fmt.Errorf("look up LID of %s: %w", chat, err)
	}

	if lid.IsEmpty() {
		return chat, nil
	}

	return lid, nil
}

// phoneUser maps a LID user to the phone number whatsmeow learned for it, for
// messages that did not carry the phone number itself.
func (c *Client) phoneUser(ctx context.Context, user messaging.Address) messaging.Address {
	lid, err := types.ParseJID(string(user))
	if err != nil || lid.Server != types.HiddenUserServer {
		return user
	}

	phone, err := c.lids.GetPNForLID(ctx, lid)
	if err != nil {
		c.log.WarnContext(ctx, "look up phone number for LID", "lid", user, "error", err)

		return user
	}

	if phone.IsEmpty() {
		return user
	}

	return messaging.Address(phone.ToNonAD().String())
}

func parseJID(raw messaging.Address) (types.JID, error) {
	jid, err := types.ParseJID(string(raw))
	if err != nil {
		return types.JID{}, fmt.Errorf("parse JID %q: %w", raw, err)
	}

	return jid, nil
}
