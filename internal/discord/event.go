package discord

import (
	"strings"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"

	"github.com/totallynotdavid/botkit/messaging"
)

func (s *session) onMessage(event *events.MessageCreate) {
	message := event.Message

	// Discord also delivers its own notices, such as "Ana pinned a message", and
	// what other bots and webhooks write.
	written := message.Type == api.MessageTypeDefault || message.Type == api.MessageTypeReply
	if !written || message.Author.Bot || message.WebhookID != nil {
		return
	}

	media := attached(message.Attachments)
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
		Media:    media,
		Quoted:   quoted(message.ReferencedMessage),
		Time:     message.CreatedAt,
	}

	if event.GuildID != nil {
		received.Group = true
		received.Community = address(*event.GuildID)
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

// quoted returns what is attached to the message a reply answers.
func quoted(answered *api.Message) *messaging.Media {
	if answered == nil {
		return nil
	}

	return attached(answered.Attachments)
}

// attached returns the first attachment. The bots read one per message.
func attached(attachments []api.Attachment) *messaging.Media {
	if len(attachments) == 0 {
		return nil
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
