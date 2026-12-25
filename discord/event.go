package discord

import (
	"strings"
	"time"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/messaging"
)

func (s *session) onMessage(event *events.MessageCreate) {
	s.receive(event.Message, event.GuildID, false)
}

func (s *session) onEdit(event *events.MessageUpdate) {
	// Discord also updates a message when it adds the preview of a link.
	if event.Message.EditedTimestamp != nil {
		s.receive(event.Message, event.GuildID, true)
	}
}

// writtenAt is when the author wrote this version of message.
func writtenAt(message api.Message) time.Time {
	if message.EditedTimestamp != nil {
		return *message.EditedTimestamp
	}

	return message.CreatedAt
}

func (s *session) receive(message api.Message, community *snowflake.ID, edited bool) {
	// Discord also delivers its own notices, such as "Ana pinned a message", and
	// what other bots and webhooks write.
	written := message.Type == api.MessageTypeDefault || message.Type == api.MessageTypeReply
	if !written || message.Author.Bot || message.WebhookID != nil {
		return
	}

	media := attached(message.Attachments, message.StickerItems)
	if message.Content == "" && media == nil {
		return
	}

	author := address(message.Author.ID)
	received := messaging.Message{
		ID:       message.ID.String(),
		Chat:     address(message.ChannelID),
		Sender:   author,
		User:     author,
		Account:  message.Author.Username + " on Discord",
		PushName: message.Author.EffectiveName(),
		Text:     message.Content,
		Tag:      tagOf(message.Content, s.client.ID()),
		Media:    media,
		Quoted:   quoted(message.ReferencedMessage, s.client.ID()),
		Time:     writtenAt(message),
		Edited:   edited,
	}

	if community != nil {
		received.Group = true
		received.Community = address(*community)
	}

	if message.Member != nil && message.Member.Nick != nil {
		received.PushName = *message.Member.Nick
	}

	s.emit(messaging.MessageReceived{Message: received})
}

func (s *session) onJoin(event *events.GuildMemberJoin) {
	if event.Member.User.Bot {
		return
	}

	joined := messaging.MemberJoined{
		Community: address(event.GuildID),
		User:      address(event.Member.User.ID),
		Name:      event.Member.EffectiveName(),
		Mention:   event.Member.Mention(),
	}

	guild, ok := s.client.Caches.Guild(event.GuildID)
	if ok && guild.SystemChannelID != nil {
		joined.Lobby = address(*guild.SystemChannelID)
	}

	s.emit(joined)
}

// tagOf returns how content mentions bot, or "". Older clients write the "!".
func tagOf(content string, bot snowflake.ID) string {
	for _, tag := range []string{"<@" + bot.String() + ">", "<@!" + bot.String() + ">"} {
		if strings.Contains(content, tag) {
			return tag
		}
	}

	return ""
}

// quoted returns the message a reply answers, or nil for one that was deleted.
func quoted(answered *api.Message, bot snowflake.ID) *messaging.Quoted {
	if answered == nil {
		return nil
	}

	return &messaging.Quoted{
		ID:      answered.ID.String(),
		Sender:  address(answered.Author.ID),
		User:    address(answered.Author.ID),
		FromBot: answered.Author.ID == bot,
		Text:    answered.Content,
		Media:   attached(answered.Attachments, answered.StickerItems),
	}
}

// stickerOf returns the sticker as an attachment, which Download fetches. Discord
// sends one sticker per message.
func stickerOf(stickers []api.MessageSticker) *messaging.Media {
	if len(stickers) == 0 {
		return nil
	}

	first := api.Sticker{ID: stickers[0].ID, FormatType: stickers[0].FormatType}

	mime := "image/png"

	switch first.FormatType {
	case api.StickerFormatTypeGIF:
		mime = "image/gif"
	case api.StickerFormatTypeLottie:
		mime = "application/json"
	case api.StickerFormatTypePNG, api.StickerFormatTypeAPNG:
	}

	return &messaging.Media{Kind: messaging.MediaSticker, MIME: mime, Raw: api.Attachment{URL: first.URL()}}
}

// attached returns the first attachment, or else the sticker. The bots read one
// per message.
func attached(attachments []api.Attachment, stickers []api.MessageSticker) *messaging.Media {
	if len(attachments) == 0 {
		return stickerOf(stickers)
	}

	first := attachments[0]
	media := &messaging.Media{Kind: messaging.MediaDocument, Raw: first}

	if first.ContentType == nil {
		return media
	}

	media.MIME = *first.ContentType

	family, _, _ := strings.Cut(media.MIME, "/")
	switch family {
	case "image":
		media.Kind = messaging.MediaImage
	case "video":
		media.Kind = messaging.MediaVideo
	case "audio":
		media.Kind = messaging.MediaAudio
	}

	return media
}
