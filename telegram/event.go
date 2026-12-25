package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/risinghq/botkit/messaging"
)

// file is the Raw of a Telegram message's media.
type file struct {
	id   string
	size int64
}

func (s *session) onUpdate(ctx context.Context, _ *telegram.Bot, update *models.Update) {
	if update.EditedMessage != nil {
		s.onEdit(ctx, update.EditedMessage)

		return
	}

	if update.CallbackQuery != nil {
		s.onPress(ctx, update.CallbackQuery)

		return
	}

	msg := update.Message
	if msg == nil {
		return
	}

	s.learn(ctx, msg)

	if msg.MigrateToChatID != 0 || msg.MigrateFromChatID != 0 {
		s.onUpgrade(ctx, msg)

		return
	}

	if len(msg.NewChatMembers) > 0 {
		s.onJoin(msg)

		return
	}

	read, ok := s.written(msg)
	if ok {
		s.emit(messaging.MessageReceived{Message: read})
	}
}

// onEdit delivers the new version of a message.
func (s *session) onEdit(ctx context.Context, msg *models.Message) {
	s.learn(ctx, msg)

	read, ok := s.written(msg)
	if !ok {
		return
	}

	read.Edited, read.Time = true, time.Unix(int64(msg.EditDate), 0)
	s.emit(messaging.MessageReceived{Message: read})
}

// written reads what a person wrote. It reports false for anything else.
func (s *session) written(msg *models.Message) (messaging.Message, bool) {
	// A message in the name of a group or a channel has no person behind it whose
	// permissions can be checked.
	if msg.From == nil || msg.From.IsBot || msg.SenderChat != nil {
		return messaging.Message{}, false
	}

	read := s.message(msg)

	return read, read.Text != "" || read.Media != nil
}

// onUpgrade handles the notice that a group became a supergroup. The old group
// and the new one each get it.
func (s *session) onUpgrade(ctx context.Context, msg *models.Message) {
	first, current := msg.Chat.ID, msg.MigrateToChatID
	if current == 0 {
		first, current = msg.MigrateFromChatID, msg.Chat.ID
	}

	err := s.groups.upgrade(ctx, first, current)
	if err != nil {
		s.log.Error("a Telegram group lost its settings", "error", err)
	}
}

// learn saves the usernames of the people in msg.
func (s *session) learn(ctx context.Context, msg *models.Message) {
	people := []*models.User{msg.From}
	if msg.ReplyToMessage != nil {
		people = append(people, msg.ReplyToMessage.From)
	}

	for i := range msg.NewChatMembers {
		people = append(people, &msg.NewChatMembers[i])
	}

	for _, user := range people {
		err := s.names.learn(ctx, user)
		if err != nil {
			s.log.Warn("could not remember a Telegram username", "error", err)
		}
	}
}

func (s *session) onJoin(msg *models.Message) {
	group := s.groups.address(place{chat: msg.Chat.ID})

	for i := range msg.NewChatMembers {
		user := &msg.NewChatMembers[i]
		if user.IsBot {
			continue
		}

		s.emit(messaging.MemberJoined{
			Community: group, Lobby: group, User: address(user.ID), Name: fullName(user), Mention: mention(user),
		})
	}
}

func (s *session) message(msg *models.Message) messaging.Message {
	chat := place{chat: msg.Chat.ID}
	if msg.IsTopicMessage {
		chat.topic = msg.MessageThreadID
	}

	text, tag := s.read(msg)
	user := address(msg.From.ID)

	read := messaging.Message{
		ID:       strconv.Itoa(msg.ID),
		Chat:     s.groups.address(chat),
		Sender:   user,
		User:     user,
		Account:  account(msg.From),
		PushName: fullName(msg.From),
		Text:     s.menu.translate(text, s.me.Username),
		Tag:      tag,
		Media:    media(msg),
		Quoted:   s.quoted(msg.ReplyToMessage),
		Time:     time.Unix(int64(msg.Date), 0),
	}

	if msg.Chat.Type != models.ChatTypePrivate {
		read.Group = true
		read.Community = s.groups.address(place{chat: msg.Chat.ID})
	}

	return read
}

// quoted returns the message that was replied to. In a topic, a message that
// replies to nothing replies to the notice that opened the topic.
func (s *session) quoted(msg *models.Message) *messaging.Quoted {
	if msg == nil || msg.ForumTopicCreated != nil {
		return nil
	}

	text, _ := s.read(msg)
	quoted := &messaging.Quoted{ID: strconv.Itoa(msg.ID), Text: text, Media: media(msg)}

	if msg.From != nil && msg.SenderChat == nil {
		quoted.Sender = address(msg.From.ID)
		quoted.User = quoted.Sender
		quoted.FromBot = msg.From.ID == s.me.ID
	}

	return quoted
}

// read returns the text or caption of msg, and the words in it that tag the
// bot. Someone without a username is mentioned by name, which others can share,
// so their ID takes its place.
func (s *session) read(msg *models.Message) (text, tag string) {
	text, entities := msg.Text, msg.Entities
	if text == "" {
		text, entities = msg.Caption, msg.CaptionEntities
	}

	// Telegram counts positions in UTF-16 units.
	units := utf16.Encode([]rune(text))

	var out strings.Builder

	end := 0

	for _, entity := range entities {
		start, stop := entity.Offset, entity.Offset+entity.Length
		if start < end || stop > len(units) {
			continue
		}

		words := string(utf16.Decode(units[start:stop]))

		switch entity.Type { //nolint:exhaustive // the others only change how text looks
		case models.MessageEntityTypeMention:
			if tag == "" && strings.EqualFold(words, "@"+s.me.Username) {
				tag = words
			}
		case models.MessageEntityTypeTextMention:
			if entity.User != nil {
				out.WriteString(string(utf16.Decode(units[end:start])))
				out.WriteString("@" + strconv.FormatInt(entity.User.ID, 10))

				end = stop
			}
		}
	}

	out.WriteString(string(utf16.Decode(units[end:])))

	return out.String(), tag
}

func media(msg *models.Message) *messaging.Media {
	attached := func(kind messaging.MediaKind, mime, id string, size int64) *messaging.Media {
		return &messaging.Media{Kind: kind, MIME: mime, Raw: file{id: id, size: size}}
	}

	switch {
	case len(msg.Photo) > 0:
		// The last one is the largest.
		photo := msg.Photo[len(msg.Photo)-1]

		return attached(messaging.MediaImage, "image/jpeg", photo.FileID, int64(photo.FileSize))
	case msg.Sticker != nil:
		return attached(messaging.MediaSticker, stickerType(msg.Sticker), msg.Sticker.FileID, int64(msg.Sticker.FileSize))
	case msg.Voice != nil:
		return attached(messaging.MediaAudio, msg.Voice.MimeType, msg.Voice.FileID, msg.Voice.FileSize)
	case msg.Audio != nil:
		return attached(messaging.MediaAudio, msg.Audio.MimeType, msg.Audio.FileID, msg.Audio.FileSize)
	case msg.Video != nil:
		return attached(messaging.MediaVideo, msg.Video.MimeType, msg.Video.FileID, msg.Video.FileSize)
	case msg.VideoNote != nil:
		return attached(messaging.MediaVideo, "video/mp4", msg.VideoNote.FileID, int64(msg.VideoNote.FileSize))
	// An animation also comes as a document, for old apps.
	case msg.Animation != nil:
		return attached(messaging.MediaVideo, msg.Animation.MimeType, msg.Animation.FileID, msg.Animation.FileSize)
	case msg.Document != nil:
		return attached(messaging.MediaDocument, msg.Document.MimeType, msg.Document.FileID, msg.Document.FileSize)
	default:
		return nil
	}
}

func stickerType(sticker *models.Sticker) string {
	switch {
	case sticker.IsVideo:
		return "video/webm"
	case sticker.IsAnimated:
		return "application/x-tgsticker"
	default:
		return "image/webp"
	}
}

func fullName(user *models.User) string {
	return strings.TrimSpace(user.FirstName + " " + user.LastName)
}

// account names the person by what they cannot make up: two people never have
// one username or one ID.
func account(user *models.User) string {
	if user.Username != "" {
		return fmt.Sprintf("@%s (%d) on Telegram", user.Username, user.ID)
	}

	return fmt.Sprintf("%d on Telegram", user.ID)
}

// mention is the Markdown that notifies user.
func mention(user *models.User) string {
	if user.Username != "" {
		return "@" + user.Username
	}

	name := strings.NewReplacer("[", "(", "]", ")", "\n", " ").Replace(fullName(user))
	if name == "" {
		name = strconv.FormatInt(user.ID, 10)
	}

	return "[" + name + "](tg://user?id=" + strconv.FormatInt(user.ID, 10) + ")"
}
