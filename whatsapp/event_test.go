package whatsapp_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/whatsapp"
)

const (
	ownLID     = "200000000000009@lid"
	alicePhone = "51900000001@s.whatsapp.net"
	aliceLID   = "200000000000001@lid"
	groupChat  = "120363000000000001@g.us"

	oggMIME = "audio/ogg"
)

func jid(raw string) types.JID {
	parsed, err := types.ParseJID(raw)
	if err != nil {
		panic(err)
	}

	return parsed
}

func sentAt() time.Time { return time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC) }

func incoming(chat, sender types.JID, msg *waE2E.Message) *events.Message {
	return &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: sender, IsGroup: chat.Server == types.GroupServer},
			ID:            "MSG1",
			PushName:      "Alice",
			Timestamp:     sentAt(),
		},
		Message: msg,
	}
}

func text(body string) *waE2E.Message { return &waE2E.Message{Conversation: new(body)} }

// direct is a text message Alice sent to the bot, edited by change.
func direct(change func(*messaging.Message)) messaging.Message {
	msg := messaging.Message{
		ID: "MSG1", Chat: alicePhone, Sender: alicePhone, User: alicePhone, PushName: "Alice", Time: sentAt(),
		Account: "+51900000001 on WhatsApp",
	}
	change(&msg)

	return msg
}

// WhatsApp names the bot by its number or by its hidden address.
func TestAMessageForTheBotIsTold(t *testing.T) {
	const greeting, question = "hello", "why?"

	t.Parallel()

	inGroup := func(body string, refers *waE2E.ContextInfo) *events.Message {
		return incoming(jid(groupChat), jid(alicePhone), &waE2E.Message{
			ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: new(body), ContextInfo: refers},
		})
	}
	answering := func(author string) *waE2E.ContextInfo {
		return &waE2E.ContextInfo{StanzaID: new("MSG0"), Participant: new(author), QuotedMessage: text("It rains.")}
	}

	for name, test := range map[string]struct {
		evt    *events.Message
		forBot bool
		rest   string
	}{
		"a tag by number": {
			inGroup("@51900000000 hello", &waE2E.ContextInfo{MentionedJID: []string{ownPhone}}), true, greeting,
		},
		"a tag by hidden address": {
			inGroup("hello @200000000000009", &waE2E.ContextInfo{MentionedJID: []string{aliceLID, ownLID}}), true, greeting,
		},
		"a tag of someone else": {
			inGroup("@51900000001 hello", &waE2E.ContextInfo{MentionedJID: []string{alicePhone}}), false, "@51900000001 hello",
		},
		"a reply to the bot":        {inGroup(question, answering(ownLID)), true, question},
		"a reply to someone else":   {inGroup(question, answering(aliceLID)), false, question},
		"a message in a group":      {inGroup(greeting, nil), false, greeting},
		"a message in its own chat": {incoming(jid(alicePhone), jid(alicePhone), text(greeting)), true, greeting},
	} {
		evt, _ := whatsapp.Translate(test.evt, jid(ownPhone), jid(ownLID))

		received, ok := evt.(messaging.MessageReceived)
		if !ok {
			t.Fatalf("%s: got %T, want a message", name, evt)
		}

		got := received.Message
		if got.ForBot() != test.forBot || got.WithoutTag() != test.rest {
			t.Errorf("%s: for the bot = %t, text %q; want %t, %q", name, got.ForBot(), got.WithoutTag(), test.forBot, test.rest)
		}

		if test.rest == question && (got.Quoted == nil || got.Quoted.ID != "MSG0" || got.Quoted.Text != "It rains." ||
			!strings.HasSuffix(string(got.Quoted.Sender), "@lid")) {
			t.Errorf("%s: quoted = %+v, want MSG0 from its hidden address", name, got.Quoted)
		}
	}
}

func TestTranslateMessages(t *testing.T) {
	t.Parallel()

	alice := jid(alicePhone)
	lid := jid(aliceLID)

	aliceDevice := alice
	aliceDevice.Device = 12

	fromLIDWithPhone := incoming(lid, lid, text("hi"))
	fromLIDWithPhone.Info.SenderAlt = alice

	toLIDWithPhone := incoming(lid, jid("200000000000009@lid"), text("!help"))
	toLIDWithPhone.Info.IsFromMe = true
	toLIDWithPhone.Info.SenderAlt = jid(ownPhone)
	toLIDWithPhone.Info.RecipientAlt = alice

	fromMe := incoming(alice, alice, text("!help"))
	fromMe.Info.IsFromMe = true

	image := &waE2E.ImageMessage{Caption: new("look"), Mimetype: new("image/jpeg")}
	gif := &waE2E.VideoMessage{Mimetype: new("video/mp4"), GifPlayback: new(true)}
	audio := &waE2E.AudioMessage{Mimetype: new(oggMIME)}
	talking := &waE2E.StickerMessage{
		Mimetype: new("image/webp"), Audio: &waE2E.StickerMessage_AudioMessage{AudioMessage: audio},
	}
	doc := &waE2E.DocumentMessage{Caption: new("voucher"), Mimetype: new("application/pdf")}

	tests := []struct {
		name string
		evt  *events.Message
		want messaging.Message
	}{
		{
			"conversation",
			incoming(alice, alice, text("!latex x^2")),
			direct(func(msg *messaging.Message) { msg.Text = "!latex x^2" }),
		},
		{
			"extended text",
			incoming(alice, alice, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: new("quoted reply")}}),
			direct(func(msg *messaging.Message) { msg.Text = "quoted reply" }),
		},
		{
			"reply to audio",
			incoming(alice, alice, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text:        new("!transcribe"),
				ContextInfo: &waE2E.ContextInfo{QuotedMessage: &waE2E.Message{AudioMessage: audio}},
			}}),
			direct(func(msg *messaging.Message) {
				msg.Text = "!transcribe"
				msg.Quoted = &messaging.Quoted{
					Media: &messaging.Media{Kind: messaging.MediaAudio, MIME: oggMIME, Raw: audio},
				}
			}),
		},
		{
			"ephemeral reply to view-once gif",
			incoming(alice, alice, &waE2E.Message{
				EphemeralMessage: &waE2E.FutureProofMessage{
					Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
						Text: new("!sticker"),
						ContextInfo: &waE2E.ContextInfo{
							QuotedMessage: &waE2E.Message{
								ViewOnceMessageV2: &waE2E.FutureProofMessage{
									Message: &waE2E.Message{VideoMessage: gif},
								},
							},
						},
					}},
				},
			}),
			direct(func(msg *messaging.Message) {
				msg.Text = "!sticker"
				msg.Quoted = &messaging.Quoted{
					Media: &messaging.Media{Kind: messaging.MediaVideo, MIME: "video/mp4", Raw: gif},
				}
			}),
		},
		{
			"image with caption",
			incoming(alice, alice, &waE2E.Message{ImageMessage: image}),
			direct(func(msg *messaging.Message) {
				msg.Text = "look"
				msg.Media = &messaging.Media{Kind: messaging.MediaImage, MIME: "image/jpeg", Raw: image}
			}),
		},
		{
			"edit",
			incoming(alice, alice, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
				Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
				Key:           &waCommon.MessageKey{ID: new("FIRST")},
				EditedMessage: text("new words"),
			}}),
			direct(func(msg *messaging.Message) { msg.ID, msg.Text, msg.Edited = "FIRST", "new words", true }),
		},
		{
			"audio without text",
			incoming(alice, alice, &waE2E.Message{AudioMessage: audio}),
			direct(func(msg *messaging.Message) {
				msg.Media = &messaging.Media{Kind: messaging.MediaAudio, MIME: oggMIME, Raw: audio}
			}),
		},
		{
			"sticker with sound",
			incoming(alice, alice, &waE2E.Message{AudioStickerMessage: &waE2E.FutureProofMessage{
				Message: &waE2E.Message{StickerMessage: talking},
			}}),
			direct(func(msg *messaging.Message) {
				msg.Media = &messaging.Media{
					Kind: messaging.MediaSticker, MIME: "image/webp",
					Raw:   talking,
					Sound: &messaging.Media{Kind: messaging.MediaAudio, MIME: oggMIME, Raw: audio},
				}
			}),
		},
		{
			"document with caption",
			incoming(alice, alice, &waE2E.Message{DocumentMessage: doc}),
			direct(func(msg *messaging.Message) {
				msg.Text = "voucher"
				msg.Media = &messaging.Media{Kind: messaging.MediaDocument, MIME: "application/pdf", Raw: doc}
			}),
		},
		{
			"group message from a device",
			incoming(jid(groupChat), aliceDevice, text("hola")),
			direct(func(msg *messaging.Message) {
				msg.Chat = groupChat
				msg.Group = true
				msg.Text = "hola"
			}),
		},
		{
			"LID sender with phone number",
			fromLIDWithPhone,
			direct(func(msg *messaging.Message) {
				msg.Sender = aliceLID
				msg.Text = "hi"
			}),
		},
		{
			"own message to a LID chat",
			toLIDWithPhone,
			direct(func(msg *messaging.Message) {
				msg.Sender = "200000000000009@lid"
				msg.User = ownPhone
				msg.Account = "+51900000000 on WhatsApp"
				msg.FromMe = true
				msg.Text = "!help"
			}),
		},
		{
			"LID sender without phone number",
			incoming(lid, lid, text("hi")),
			direct(func(msg *messaging.Message) {
				msg.Chat = aliceLID
				msg.Sender = aliceLID
				msg.User = aliceLID
				msg.Account = "a hidden number on WhatsApp"
				msg.Text = "hi"
			}),
		},
		{
			"own message",
			fromMe,
			direct(func(msg *messaging.Message) {
				msg.FromMe = true
				msg.Text = "!help"
			}),
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, ok := whatsapp.Translate(testCase.evt, jid(ownPhone), jid(ownLID))
			if !ok {
				t.Fatal("message dropped")
			}

			want := messaging.MessageReceived{Message: testCase.want}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Translate() =\n%+v\nwant\n%+v", got, want)
			}
		})
	}
}

func TestTranslateDropsMessagesWithoutContent(t *testing.T) {
	t.Parallel()

	alice := jid(alicePhone)
	newsletter := types.NewJID("120363000000000002", types.NewsletterServer)

	tests := []struct {
		name string
		evt  *events.Message
	}{
		{"status update", incoming(types.StatusBroadcastJID, alice, text("my status"))},
		{"newsletter post", incoming(newsletter, newsletter, text("news"))},
		{"reaction", incoming(alice, alice, &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: new("👍")}})},
		{"protocol message", incoming(alice, alice, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{}})},
		{"blank text", incoming(alice, alice, text("  \n"))},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, ok := whatsapp.Translate(testCase.evt, jid(ownPhone), jid(ownLID))
			if ok {
				t.Errorf("Translate() = %+v, want dropped", got)
			}
		})
	}
}

func TestTranslateConnectionEvents(t *testing.T) {
	t.Parallel()

	for evt, want := range map[any]messaging.Event{
		&events.Connected{}:    messaging.Connected{},
		&events.Disconnected{}: messaging.Disconnected{},
	} {
		got, ok := whatsapp.Translate(evt, jid(ownPhone), jid(ownLID))
		if !ok || got != want {
			t.Errorf("Translate(%T) = %#v, %t, want %#v", evt, got, ok, want)
		}
	}
}

func TestTranslateSessionEnds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		evt       any
		reason    messaging.SessionEndReason
		detailHas string
	}{
		{
			name:      "logged out on connect",
			evt:       &events.LoggedOut{OnConnect: true, Reason: events.ConnectFailureLoggedOut},
			reason:    messaging.LoggedOut,
			detailHas: "401",
		},
		{
			name:      "device removed while connected",
			evt:       &events.LoggedOut{OnConnect: false, Reason: events.ConnectFailureLoggedOut},
			reason:    messaging.LoggedOut,
			detailHas: "401",
		},
		{
			name:      "main device gone",
			evt:       &events.LoggedOut{OnConnect: true, Reason: events.ConnectFailureMainDeviceGone},
			reason:    messaging.LoggedOut,
			detailHas: "403",
		},
		{name: "replaced", evt: &events.StreamReplaced{}, reason: messaging.Replaced},
		{
			name:      "temporary ban",
			evt:       &events.TemporaryBan{Code: events.TempBanSentToTooManyPeople, Expire: 2 * time.Hour},
			reason:    messaging.Banned,
			detailHas: "2h0m0s",
		},
		{name: "outdated", evt: &events.ClientOutdated{}, reason: messaging.Outdated},
		{
			name:      "unknown connect failure",
			evt:       &events.ConnectFailure{Reason: events.ConnectFailureReason(499), Message: "nope"},
			reason:    messaging.Refused,
			detailHas: "499",
		},
		{
			name:      "token refresh failed",
			evt:       &events.CATRefreshError{Error: context.DeadlineExceeded},
			reason:    messaging.Refused,
			detailHas: "CAT refresh failed",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, _ := whatsapp.Translate(testCase.evt, jid(ownPhone), jid(ownLID))

			ended, ok := got.(messaging.SessionEnded)
			if !ok {
				t.Fatalf("Translate() = %#v, want a SessionEnded", got)
			}

			if ended.Reason != testCase.reason {
				t.Errorf("reason = %s, want %s", ended.Reason, testCase.reason)
			}

			if !strings.Contains(ended.Detail, testCase.detailHas) {
				t.Errorf("detail = %q, want it to contain %q", ended.Detail, testCase.detailHas)
			}

			if ended.Remedy == "" {
				t.Error("no remedy, so the operator is not told what to do")
			}
		})
	}
}

func TestTranslateIgnoresOtherEvents(t *testing.T) {
	t.Parallel()

	for _, evt := range []any{
		&events.Receipt{},
		&events.KeepAliveTimeout{ErrorCount: 1},
		&events.PushName{},
		&events.QR{Codes: []string{"never shown"}},
	} {
		got, ok := whatsapp.Translate(evt, jid(ownPhone), jid(ownLID))
		if ok {
			t.Errorf("Translate(%T) = %#v, want ignored", evt, got)
		}
	}
}
