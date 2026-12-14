package whatsapp

import (
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/totallynotdavid/botkit/internal/bot"
)

// translate maps a whatsmeow event to a runtime event. It reports false for
// events the runtime has no use for.
//
//nolint:ireturn // bot.Event is the sealed set every whatsmeow event maps into.
func translate(evt any) (bot.Event, bool) {
	switch typed := evt.(type) {
	case *events.Message:
		msg, ok := toMessage(typed)
		if !ok {
			return nil, false
		}

		return bot.MessageReceived{Message: msg}, true
	case *events.Connected:
		return bot.Connected{}, true
	case *events.Disconnected:
		return bot.Disconnected{}, true
	case events.PermanentDisconnect:
		return sessionEnded(typed), true
	default:
		return nil, false
	}
}

// sessionEnded names the reason for each event after which whatsmeow stops
// reconnecting. Those without a known remedy are reported as refused.
func sessionEnded(evt events.PermanentDisconnect) bot.SessionEnded {
	switch typed := evt.(type) {
	case *events.LoggedOut:
		return bot.SessionEnded{
			Reason: bot.LoggedOut,
			Detail: typed.Reason.String(),
			Remedy: "the device was unlinked from the account; run the pair command to link it again",
		}
	case *events.StreamReplaced:
		return bot.SessionEnded{
			Reason: bot.Replaced,
			Remedy: "another process is using this session; stop it, then start the bot again",
		}
	case *events.TemporaryBan:
		return bot.SessionEnded{
			Reason: bot.Banned,
			Detail: typed.String(),
			Remedy: "WhatsApp banned the account for now; start the bot again after the ban expires",
		}
	case *events.ClientOutdated:
		return bot.SessionEnded{
			Reason: bot.Outdated,
			Remedy: "WhatsApp rejected this client version; update the bot",
		}
	default:
		return bot.SessionEnded{
			Reason: bot.Refused,
			Detail: evt.PermanentDisconnectDescription(),
			Remedy: "WhatsApp refused the connection; check the detail, then start the bot again",
		}
	}
}

// toMessage keeps messages from direct chats and groups that carry text or
// media. Status updates, broadcast lists, newsletters, reactions and protocol
// messages are dropped. The event does not say which community a group is in.
func toMessage(evt *events.Message) (bot.Message, bool) {
	info := evt.Info

	switch info.Chat.Server {
	case types.DefaultUserServer, types.HiddenUserServer, types.GroupServer:
	default:
		return bot.Message{}, false
	}

	msg := unwrap(evt.Message)

	text, media := content(msg)
	if strings.TrimSpace(text) == "" && media == nil {
		return bot.Message{}, false
	}

	user := address(phoneJID(info.Sender, info.SenderAlt))

	// A reply carries its original attachment inside its ContextInfo.
	_, quoted := content(unwrap(quotedMessage(msg)))

	return bot.Message{
		ID:       info.ID,
		Chat:     address(chatJID(info.MessageSource)),
		Sender:   address(info.Sender),
		User:     user,
		Account:  account(user),
		PushName: info.PushName,
		Group:    info.IsGroup,
		FromMe:   info.IsFromMe,
		Text:     text,
		Media:    media,
		Quoted:   quoted,
		Time:     info.Timestamp,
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

// account is the bot.Message Account of user.
func account(user bot.Address) string {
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

func quotedMessage(msg *waE2E.Message) *waE2E.Message {
	switch {
	case msg.GetExtendedTextMessage() != nil:
		return msg.GetExtendedTextMessage().GetContextInfo().GetQuotedMessage()
	case msg.GetImageMessage() != nil:
		return msg.GetImageMessage().GetContextInfo().GetQuotedMessage()
	case msg.GetVideoMessage() != nil:
		return msg.GetVideoMessage().GetContextInfo().GetQuotedMessage()
	case msg.GetDocumentMessage() != nil:
		return msg.GetDocumentMessage().GetContextInfo().GetQuotedMessage()
	default:
		return nil
	}
}

func content(msg *waE2E.Message) (string, *bot.Media) {
	switch {
	case msg.GetConversation() != "":
		return msg.GetConversation(), nil
	case msg.GetExtendedTextMessage() != nil:
		return msg.GetExtendedTextMessage().GetText(), nil
	case msg.GetImageMessage() != nil:
		img := msg.GetImageMessage()

		return img.GetCaption(), &bot.Media{Kind: bot.MediaImage, MIME: img.GetMimetype(), Raw: img}
	case msg.GetVideoMessage() != nil:
		vid := msg.GetVideoMessage()

		return vid.GetCaption(), &bot.Media{Kind: bot.MediaVideo, MIME: vid.GetMimetype(), Raw: vid}
	case msg.GetDocumentMessage() != nil:
		doc := msg.GetDocumentMessage()

		return doc.GetCaption(), &bot.Media{Kind: bot.MediaDocument, MIME: doc.GetMimetype(), Raw: doc}
	case msg.GetAudioMessage() != nil:
		aud := msg.GetAudioMessage()

		return "", &bot.Media{Kind: bot.MediaAudio, MIME: aud.GetMimetype(), Raw: aud}
	case msg.GetStickerMessage() != nil:
		sticker := msg.GetStickerMessage()

		return "", &bot.Media{Kind: bot.MediaSticker, MIME: sticker.GetMimetype(), Raw: sticker}
	default:
		return "", nil
	}
}
