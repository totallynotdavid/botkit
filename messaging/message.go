// Package messaging is what a bot and a messaging service say to each other:
// the messages and events an app sees, the Chat it answers with and the
// Transport a service implements. Apps and their tests depend on it and never
// on a service's library.
package messaging

import (
	"strings"
	"time"
)

// Address names a user or a chat on one messaging service. What follows the "@"
// tells the service, as in "51999999999@s.whatsapp.net" or
// "80351110224678912@discord", so addresses of two services never meet. The
// runtime and the apps only compare and store it.
type Address string

// Message is an incoming message that carries text, media, or both.
type Message struct {
	ID string
	// Chat is where replies go: the group, or the other party of a direct chat.
	Chat Address
	// Sender is the author's address as the service delivered it. On WhatsApp it
	// may be a LID ("...@lid"), which reactions need.
	Sender Address
	// User is the author's lasting address: the phone-number JID on WhatsApp when
	// it disclosed one, and Sender otherwise. Stored data and rate limits key on
	// it.
	User Address
	// Account is how people tell User's account apart on its service, with the
	// service: "+51999999999 on WhatsApp". Unlike PushName, the author cannot make
	// it read as someone else's.
	Account  string
	PushName string
	// Group is set when the chat has more members than the author and the bot.
	Group bool
	// Community is the community a group chat belongs to: a Discord server, where
	// Chat is one channel of it, or a WhatsApp community, where Chat is one group
	// of it. A WhatsApp group in no community is its own. Community is "" in a
	// direct chat, on services without communities, and while the service has not
	// told which one it is.
	Community Address
	// FromMe is set for messages sent by the bot's own account, for example
	// typed on the phone a WhatsApp bot is paired with.
	FromMe bool
	// Text is the message body or the media caption.
	Text string
	// Tag is how Text writes the mention of the bot, such as "@51999999999" or
	// "<@80351110224678912>". It is "" when the message does not mention the bot.
	Tag   string
	Media *Media
	// Quoted is the message this one replies to, if any.
	Quoted *Quoted
	Time   time.Time
	// Edited is set when the author changed a message the bot may have had
	// before. ID is that of the first version. Only a Screener gets it.
	Edited bool
	// Pressed is set when the author pressed a Button, and Text is its command.
	// A Screener does not get it, for the author wrote nothing.
	Pressed bool
}

// ForBot reports whether the author is talking to the bot: in a direct chat, by
// mentioning it, or by replying to one of its messages.
func (m Message) ForBot() bool {
	return !m.Group || m.Tag != "" || m.Quoted != nil && m.Quoted.FromBot
}

// WithoutTag is Text without the mention of the bot.
func (m Message) WithoutTag() string {
	if m.Tag == "" {
		return m.Text
	}

	return strings.TrimSpace(strings.ReplaceAll(m.Text, m.Tag, ""))
}

// QuotedMedia is what is attached to the message this one replies to, if any.
func (m Message) QuotedMedia() *Media {
	if m.Quoted == nil {
		return nil
	}

	return m.Quoted.Media
}

// Quoted is a message that another one replies to.
type Quoted struct {
	ID string
	// Sender is the author's address as the service delivered it, like
	// Message.Sender.
	Sender Address
	// User is the author's address, in the form of Message.User when the service
	// disclosed it.
	User Address
	// FromBot is set when the bot wrote the message.
	FromBot bool
	// Text is the message body or the media caption.
	Text  string
	Media *Media
}

// Sent is a text the bot sent. Transport.EditText changes it.
type Sent struct {
	Chat Address
	// IDs are the messages that hold the text, in order. A service that limits
	// the length of a message splits a long text over several.
	IDs []string
}

// MediaKind names the kind of attachment a message carries.
type MediaKind string

const (
	MediaImage    MediaKind = "image"
	MediaVideo    MediaKind = "video"
	MediaAudio    MediaKind = "audio"
	MediaDocument MediaKind = "document"
	MediaSticker  MediaKind = "sticker"
)

// Media describes an attachment. Its bytes are fetched on demand with
// Transport.Download.
type Media struct {
	Kind MediaKind
	MIME string
	// Pass Media back to the Transport that produced it. Other transports cannot
	// download its Raw value.
	Raw any
	// Sound is what a sticker plays, or nil when it is silent.
	Sound *Media
}

// IsAudio reports whether the media is a recording, sent as one or as a file.
func (m *Media) IsAudio() bool {
	return m.Kind == MediaAudio || strings.HasPrefix(m.MIME, "audio/")
}

// Image is an image to send.
type Image struct {
	Data    []byte
	MIME    string
	Caption string
}

// File is a video or a document to send.
type File struct {
	// Name is what the reader sees, with its extension, such as "report.pdf".
	Name    string
	Data    []byte
	MIME    string
	Caption string
	// Video is what a reader sees of a video before they download it, or nil.
	Video *Video
}

// Video describes the picture of a video.
type Video struct {
	Seconds, Width, Height uint32
	// Cover is a JPEG of up to 320 pixels a side and 200 kB, or nil.
	Cover []byte
}

// Plays reports whether every service plays the file in the chat, as a video. The
// others are documents.
func (f File) Plays() bool { return f.MIME == "video/mp4" }

// Sticker is a WebP sticker to send.
type Sticker struct {
	Data     []byte
	Animated bool
	// Sound is what the sticker plays, or nil. Only WhatsApp has such stickers, and
	// the other services send it silent.
	Sound *Audio
}

// Audio is an audio clip or voice note to send.
type Audio struct {
	Data      []byte
	MIME      string
	Seconds   uint32
	VoiceNote bool
}

// Extension is the one of a file that holds the audio, without the dot. Players
// go by it.
func (a Audio) Extension() string {
	kind, _, _ := strings.Cut(a.MIME, ";")

	switch kind = strings.TrimSpace(strings.TrimPrefix(kind, "audio/")); kind {
	case "":
		return "ogg"
	case "mp4":
		return "m4a"
	case "mpeg":
		return "mp3"
	default:
		return kind
	}
}
