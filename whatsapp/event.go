package whatsapp

import (
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/risinghq/botkit/messaging"
)

// translate maps a whatsmeow event to a runtime event. It reports false for
// events the runtime has no use for.
//
//nolint:ireturn // messaging.Event is the sealed set every whatsmeow event maps into.
func translate(evt any, bot self) (messaging.Event, bool) {
	switch typed := evt.(type) {
	case *events.Message:
		msg, ok := toMessage(typed, bot)
		if !ok {
			return nil, false
		}

		return messaging.MessageReceived{Message: msg}, true
	case *events.Connected:
		return messaging.Connected{}, true
	case *events.Disconnected:
		return messaging.Disconnected{}, true
	case events.PermanentDisconnect:
		return sessionEnded(typed), true
	default:
		return nil, false
	}
}

// sessionEnded names the reason for each event after which whatsmeow stops
// reconnecting. Those without a known remedy are reported as refused.
func sessionEnded(evt events.PermanentDisconnect) messaging.SessionEnded {
	switch typed := evt.(type) {
	case *events.LoggedOut:
		return messaging.SessionEnded{
			Reason: messaging.LoggedOut,
			Detail: typed.Reason.String(),
			Remedy: "the device was unlinked from the account; run the pair command to link it again",
		}
	case *events.StreamReplaced:
		return messaging.SessionEnded{
			Reason: messaging.Replaced,
			Remedy: "another process is using this session; stop it, then start the bot again",
		}
	case *events.TemporaryBan:
		return messaging.SessionEnded{
			Reason: messaging.Banned,
			Detail: typed.String(),
			Remedy: "WhatsApp banned the account for now; start the bot again after the ban expires",
		}
	case *events.ClientOutdated:
		return messaging.SessionEnded{
			Reason: messaging.Outdated,
			Remedy: "WhatsApp rejected this client version; update the bot",
		}
	default:
		return messaging.SessionEnded{
			Reason: messaging.Refused,
			Detail: evt.PermanentDisconnectDescription(),
			Remedy: "WhatsApp refused the connection; check the detail, then start the bot again",
		}
	}
}

// toMessage keeps messages from direct chats and groups that carry text or
// media. Status updates, broadcast lists, newsletters, reactions and protocol
// messages are dropped. The event does not say which community a group is in.
func toMessage(evt *events.Message, bot self) (messaging.Message, bool) {
	info := evt.Info

	switch info.Chat.Server {
	case types.DefaultUserServer, types.HiddenUserServer, types.GroupServer:
	default:
		return messaging.Message{}, false
	}

	messageID, msg := info.ID, unwrap(evt.Message)

	// An edit is a protocol message that names the first version.
	edit := msg.GetProtocolMessage()
	edited := edit.GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT

	if edited {
		messageID, msg = edit.GetKey().GetID(), unwrap(edit.GetEditedMessage())
	}

	text, media := content(msg)
	if strings.TrimSpace(text) == "" && media == nil {
		return messaging.Message{}, false
	}

	user := address(phoneJID(info.Sender, info.SenderAlt))
	refers := contextInfo(msg)

	return messaging.Message{
		ID:       messageID,
		Chat:     address(chatJID(info.MessageSource)),
		Sender:   address(info.Sender),
		User:     user,
		Account:  account(user),
		PushName: info.PushName,
		Group:    info.IsGroup,
		FromMe:   info.IsFromMe,
		Text:     text,
		Tag:      bot.tagOf(refers),
		Media:    media,
		Quoted:   bot.quoted(refers),
		Time:     info.Timestamp,
		Edited:   edited,
	}, true
}

// chatJID names a direct chat by the phone number of the person it is with.
func chatJID(source types.MessageSource) types.JID {
	if source.IsFromMe {
		return phoneJID(source.Chat, source.RecipientAlt)
	}

	return phoneJID(source.Chat, source.SenderAlt)
}

// phoneJID prefers the phone-number address of a person that WhatsApp addressed
// by LID, because owners, users and chats are configured by phone number. A group
// has only one address.
func phoneJID(jid, alt types.JID) types.JID {
	if jid.Server == types.HiddenUserServer && alt.Server == types.DefaultUserServer {
		return alt.ToNonAD()
	}

	return jid.ToNonAD()
}

// account is the messaging.Message Account of user.
func account(user messaging.Address) string {
	number, known := strings.CutSuffix(string(user), "@"+types.DefaultUserServer)
	if !known {
		return "a hidden number on WhatsApp"
	}

	return "+" + number + " on WhatsApp"
}

func unwrap(msg *waE2E.Message) *waE2E.Message {
	const maxUnwrapDepth = 5

	for range maxUnwrapDepth {
		if msg == nil {
			return nil
		}

		next := innerMessage(msg)
		if next == nil {
			return msg
		}

		msg = next
	}

	return msg
}

func innerMessage(msg *waE2E.Message) *waE2E.Message {
	switch {
	case msg.GetAudioStickerMessage() != nil:
		return msg.GetAudioStickerMessage().GetMessage()
	case msg.GetEphemeralMessage() != nil:
		return msg.GetEphemeralMessage().GetMessage()
	case msg.GetViewOnceMessage() != nil:
		return msg.GetViewOnceMessage().GetMessage()
	case msg.GetViewOnceMessageV2() != nil:
		return msg.GetViewOnceMessageV2().GetMessage()
	case msg.GetViewOnceMessageV2Extension() != nil:
		return msg.GetViewOnceMessageV2Extension().GetMessage()
	case msg.GetDocumentWithCaptionMessage() != nil:
		return msg.GetDocumentWithCaptionMessage().GetMessage()
	default:
		return nil
	}
}

// contextInfo is what msg refers to: the people it mentions and the message it
// replies to.
func contextInfo(msg *waE2E.Message) *waE2E.ContextInfo {
	switch {
	case msg.GetExtendedTextMessage() != nil:
		return msg.GetExtendedTextMessage().GetContextInfo()
	case msg.GetImageMessage() != nil:
		return msg.GetImageMessage().GetContextInfo()
	case msg.GetVideoMessage() != nil:
		return msg.GetVideoMessage().GetContextInfo()
	case msg.GetDocumentMessage() != nil:
		return msg.GetDocumentMessage().GetContextInfo()
	case msg.GetAudioMessage() != nil:
		return msg.GetAudioMessage().GetContextInfo()
	case msg.GetStickerMessage() != nil:
		return msg.GetStickerMessage().GetContextInfo()
	default:
		return nil
	}
}

// self is the bot's own account, which WhatsApp names by either address.
type self struct {
	phone, lid types.JID
}

func (s self) is(jid types.JID) bool {
	jid = jid.ToNonAD()

	return !jid.IsEmpty() && (jid == s.phone.ToNonAD() || jid == s.lid.ToNonAD())
}

// tagOf returns how the text of a message mentions the bot, or "".
func (s self) tagOf(info *waE2E.ContextInfo) string {
	for _, raw := range info.GetMentionedJID() {
		jid, err := types.ParseJID(raw)
		if err == nil && s.is(jid) {
			return "@" + jid.User
		}
	}

	return ""
}

// quoted returns the message that info replies to, or nil.
func (s self) quoted(info *waE2E.ContextInfo) *messaging.Quoted {
	if info.GetQuotedMessage() == nil {
		return nil
	}

	text, media := content(unwrap(info.GetQuotedMessage()))
	quoted := &messaging.Quoted{ID: info.GetStanzaID(), Text: text, Media: media}

	author, err := types.ParseJID(info.GetParticipant())
	if err == nil && !author.IsEmpty() {
		quoted.Sender = address(author.ToNonAD())
		quoted.User = quoted.Sender
		quoted.FromBot = s.is(author)
	}

	return quoted
}

func stickerOf(sticker *waE2E.StickerMessage) *messaging.Media {
	media := &messaging.Media{Kind: messaging.MediaSticker, MIME: sticker.GetMimetype(), Raw: sticker}

	if sound := sticker.GetAudioMessage(); sound != nil {
		media.Sound = &messaging.Media{Kind: messaging.MediaAudio, MIME: sound.GetMimetype(), Raw: sound}
	}

	return media
}

func content(msg *waE2E.Message) (string, *messaging.Media) {
	switch {
	case msg.GetConversation() != "":
		return msg.GetConversation(), nil
	case msg.GetExtendedTextMessage() != nil:
		return msg.GetExtendedTextMessage().GetText(), nil
	case msg.GetImageMessage() != nil:
		img := msg.GetImageMessage()

		return img.GetCaption(), &messaging.Media{Kind: messaging.MediaImage, MIME: img.GetMimetype(), Raw: img}
	case msg.GetVideoMessage() != nil:
		vid := msg.GetVideoMessage()

		return vid.GetCaption(), &messaging.Media{Kind: messaging.MediaVideo, MIME: vid.GetMimetype(), Raw: vid}
	case msg.GetDocumentMessage() != nil:
		doc := msg.GetDocumentMessage()

		return doc.GetCaption(), &messaging.Media{Kind: messaging.MediaDocument, MIME: doc.GetMimetype(), Raw: doc}
	case msg.GetAudioMessage() != nil:
		aud := msg.GetAudioMessage()

		return "", &messaging.Media{Kind: messaging.MediaAudio, MIME: aud.GetMimetype(), Raw: aud}
	case msg.GetStickerMessage() != nil:
		return "", stickerOf(msg.GetStickerMessage())
	default:
		return "", nil
	}
}
