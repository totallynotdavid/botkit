package telegram_test

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/telegram"
)

func TestReceive(t *testing.T) {
	t.Parallel()

	base := messaging.Message{
		ID: "7", Chat: group, Community: group, Group: true, Sender: ana, User: ana, PushName: "Ana",
		Account: "@ana_p (11) on Telegram", Time: time.Unix(1700000000, 0),
	}

	tests := []struct {
		name string
		msg  object
		want func(*messaging.Message)
	}{
		{"text", object{"text": "hi"}, func(m *messaging.Message) { m.Text = "hi" }},
		{
			"private chat",
			object{"text": "hi", "chat": object{"id": 11, "type": "private"}},
			func(m *messaging.Message) { m.Text, m.Chat, m.Community, m.Group = "hi", ana, "", false },
		},
		{
			"topic whose messages reply to its notice",
			object{
				"text": "hi", "is_topic_message": true, "message_thread_id": 45,
				"reply_to_message": object{"message_id": 45, "forum_topic_created": object{"name": "News"}},
			},
			func(m *messaging.Message) { m.Text, m.Chat = "hi", "-1005:45@telegram" },
		},
		{
			"tag and a person without a username, after an emoji of two units",
			object{"text": "😀 @Kit_Bot greet Luis now", "entities": []object{
				{"type": "mention", "offset": 3, "length": 8},
				{"type": "text_mention", "offset": 18, "length": 4, "user": person(12, "Luis", "")},
			}},
			func(m *messaging.Message) { m.Text, m.Tag = "😀 @Kit_Bot greet @12 now", "@Kit_Bot" },
		},
		{
			"command from the menu",
			object{"text": "/add_note@kit_bot buy bread"},
			func(m *messaging.Message) { m.Text = "!add-note buy bread" },
		},
		{
			"command of another bot",
			object{"text": "/add_note@other_bot buy bread"},
			func(m *messaging.Message) { m.Text = "/add_note@other_bot buy bread" },
		},
		{"start", object{"text": "/start"}, func(m *messaging.Message) { m.Text = "!help" }},
		{
			"reply to the bot",
			object{"text": "why?", "reply_to_message": object{
				"message_id": 6, "text": "No.", "from": object{"id": 900, "is_bot": true},
			}},
			func(m *messaging.Message) {
				m.Text = "why?"
				m.Quoted = &messaging.Quoted{ID: "6", Sender: "900@telegram", User: "900@telegram", FromBot: true, Text: "No."}
			},
		},
	}

	service := newService(t)
	service.client.OfferCommands([]messaging.CommandSpec{
		{Name: "help", Typed: "!help"}, {Name: "add-note", Typed: "!add-note"},
	})

	err := service.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	service.event()

	for _, test := range tests {
		want := base
		test.want(&want)

		got, isMessage := service.receive(fromAna(test.msg)).(messaging.MessageReceived)
		if !isMessage || !reflect.DeepEqual(got.Message, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", test.name, got.Message, want)
		}
	}
}

func TestReceivesAnEditAsTheSameMessage(t *testing.T) {
	t.Parallel()

	service := connected(t)
	edit := fromAna(object{"text": "new words", "edit_date": 1700000060})

	got, isMessage := service.receive(object{"edited_message": edit}).(messaging.MessageReceived)
	if !isMessage || !got.Message.Edited || got.Message.Text != "new words" || got.Message.Time.Unix() != 1700000060 {
		t.Errorf("got %+v, want the edit", got)
	}
}

// Anyone can write as a channel, and an anonymous admin has no ID to check.
func TestIgnoresMessagesWithoutAPerson(t *testing.T) {
	t.Parallel()

	service := connected(t)
	service.updates <- fromAna(object{"text": "as a channel", "sender_chat": object{"id": -1009, "type": "channel"}})

	service.updates <- fromAna(object{"text": "as a bot", "from": object{"id": 13, "is_bot": true}})

	service.updates <- fromAna(object{"pinned_message": object{"message_id": 2}})

	got, isMessage := service.receive(fromAna(object{"text": "in person"})).(messaging.MessageReceived)
	if !isMessage || got.Message.Text != "in person" {
		t.Errorf("got %+v, want only the message of a person", got)
	}
}

func TestMemberJoined(t *testing.T) {
	t.Parallel()

	got := connected(t).receive(fromAna(object{"new_chat_members": []object{
		{"id": 13, "is_bot": true, "first_name": "Bot"}, person(12, "Luis [x]", ""),
	}}))
	want := messaging.MemberJoined{
		Community: group, Lobby: group, User: luis, Name: "Luis [x]", Mention: "[Luis (x)](tg://user?id=12)",
	}

	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestDownload(t *testing.T) {
	t.Parallel()

	service := connected(t)

	got, isMessage := service.receive(fromAna(object{"caption": "look", "photo": []object{
		{"file_id": "small", "file_size": 10}, {"file_id": "large", "file_size": 90},
	}})).(messaging.MessageReceived)
	if !isMessage || got.Message.Media == nil || got.Message.Media.Kind != messaging.MediaImage || got.Message.Text != "look" {
		t.Fatalf("got %+v, want an image with its caption", got)
	}

	data, err := service.client.Download(t.Context(), got.Message.Media)
	if err != nil || string(data) != "content of photos/large" {
		t.Errorf("Download = %q, %v", data, err)
	}

	_, err = service.client.Download(t.Context(), &messaging.Media{Raw: "foreign"})
	if !errors.Is(err, telegram.ErrForeignMedia) {
		t.Errorf("Download of foreign media: %v", err)
	}
}

func TestSendTextFormatsMarkdown(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"a < b & c":                      "a &lt; b &amp; c",
		"**bold _and_ ~~old~~**":         "<b>bold _and_ <s>old</s></b>",
		"***both***":                     "<b><i>both</i></b>",
		"# Title\ntext":                  "<b>Title</b>\ntext",
		"`a**b**<c>`":                    "<code>a**b**&lt;c&gt;</code>",
		"```go\nx := **y\n```":           "<pre><code class=\"language-go\">x := **y</code></pre>",
		"[a & b](https://x.pe/?a=1&b=2)": `<a href="https://x.pe/?a=1&amp;b=2">a &amp; b</a>`,
		"[Luis](tg://user?id=12)":        `<a href="tg://user?id=12">Luis</a>`,
		"[bad](javascript:x)":            "[bad](javascript:x)",
		"https://x.pe/a**b**c":           "https://x.pe/a**b**c",
		"@john_doe wrote 2 * 3 * 4 = 24": "@john_doe wrote 2 * 3 * 4 = 24",
		"unclosed ** and ``` stay as is": "unclosed ** and ``` stay as is",
	}
	service := connected(t)

	for text, want := range tests {
		_, err := service.client.SendText(t.Context(), "-1005:45@telegram", text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}

		sent := service.sent("sendMessage")
		got := sent[len(sent)-1].fields

		if got["text"] != want || got["parse_mode"] != "HTML" || got["chat_id"] != groupID || got["message_thread_id"] != "45" {
			t.Errorf("%q: sent %v, want the text %q", text, got, want)
		}
	}
}

func TestSendTextShowsCommandsWithASlash(t *testing.T) {
	t.Parallel()

	service := newService(t)
	service.client.OfferCommands([]messaging.CommandSpec{
		{Name: "add", Typed: "!add"}, {Name: "add-note", Typed: "!add-note"},
	})

	err := service.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.client.SendText(t.Context(), group, "`!add` or `!add-note <text>`, not `!added`. Stop!add")
	if err != nil {
		t.Fatal(err)
	}

	want := "<code>/add</code> or <code>/add_note &lt;text&gt;</code>, not <code>!added</code>. Stop!add"
	if got := service.sent("sendMessage")[0].fields["text"]; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

// In a group, Telegram gives a bot only the messages that reply to it.
func TestAskTextOpensAReplyInAGroup(t *testing.T) {
	t.Parallel()

	service := connected(t)
	question := strings.Repeat("a", 4096) + "What?"

	for _, asked := range []messaging.Message{{ID: "7", Chat: group, Group: true}, {ID: "8", Chat: ana}} {
		_, err := messaging.AskText(t.Context(), service.client, asked, question)
		if err != nil {
			t.Fatal(err)
		}
	}

	sent := service.sent("sendMessage")
	if len(sent) != 4 {
		t.Fatalf("sent %d messages, want two for each question", len(sent))
	}

	forced := sent[1].fields
	if !strings.Contains(forced["reply_markup"], `"force_reply":true`) ||
		!strings.Contains(forced["reply_markup"], `"selective":true`) ||
		!strings.Contains(forced["reply_parameters"], `"message_id":7`) {
		t.Errorf("the question in the group is %v, want a reply forced on whoever wrote message 7", forced)
	}

	for _, index := range []int{0, 2, 3} {
		if markup := sent[index].fields["reply_markup"]; markup != "" {
			t.Errorf("message %d has %q, want a plain message", index, markup)
		}
	}
}

// Telegram counts an emoji as two characters.
func TestEditTextFitsTheMessagesToTheText(t *testing.T) {
	t.Parallel()

	service := connected(t)
	long := strings.Repeat("😀", 2048)

	sent, err := service.client.SendText(t.Context(), group, long+"rest")
	if err != nil || len(sent.IDs) != 2 {
		t.Fatalf("SendText = %+v, %v, want two messages", sent, err)
	}

	service.answer("editMessageText", func(call) object {
		return refuse(http.StatusBadRequest, "Bad Request: message is not modified")
	})

	short, err := service.client.EditText(t.Context(), sent, "short")
	if err != nil || !reflect.DeepEqual(short.IDs, sent.IDs[:1]) {
		t.Errorf("EditText = %+v, %v, want only the first message", short, err)
	}

	if deleted := service.sent("deleteMessage"); len(deleted) != 1 || deleted[0].fields["message_id"] != sent.IDs[1] {
		t.Errorf("deleted %v, want the second message", deleted)
	}

	grown, err := service.client.EditText(t.Context(), short, long+"rest")
	if err != nil || len(grown.IDs) != 2 || grown.IDs[0] != short.IDs[0] {
		t.Errorf("EditText = %+v, %v, want a second message", grown, err)
	}
}

func TestSendWaitsWhenTelegramAsks(t *testing.T) {
	t.Parallel()

	service := connected(t)
	service.answer("sendVoice", func(call) object {
		if len(service.sent("sendVoice")) > 1 {
			return nil
		}

		answer := refuse(http.StatusTooManyRequests, "Too Many Requests: retry after 1")
		answer["parameters"] = object{"retry_after": 1}

		return answer
	})

	err := service.client.SendAudio(t.Context(), group,
		messaging.Audio{Data: []byte("opus"), MIME: "audio/ogg; codecs=opus", VoiceNote: true})
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("sendVoice")
	if len(sent) != 2 || sent[1].file != "audio.ogg: opus" {
		t.Errorf("sent %v, want the whole file twice", sent)
	}
}

func TestSendFile(t *testing.T) {
	t.Parallel()

	service := connected(t)

	for method, file := range map[string]messaging.File{
		"sendVideo":    {Name: "cat.mp4", Data: []byte("mp4"), MIME: "video/mp4", Caption: "A **cat**"},
		"sendDocument": {Name: "cat.csv", Data: []byte("a,b"), MIME: "text/csv", Caption: "A **cat**"},
	} {
		err := service.client.SendFile(t.Context(), group, file)
		if err != nil {
			t.Fatal(err)
		}

		sent := service.sent(method)
		if len(sent) != 1 || sent[0].file != file.Name+": "+string(file.Data) ||
			sent[0].fields["caption"] != "A <b>cat</b>" {
			t.Errorf("%s got %v, want %s", method, sent, file.Name)
		}
	}
}

func TestAVideoIsShownBeforeItIsDownloaded(t *testing.T) {
	t.Parallel()

	service := connected(t)

	err := service.client.SendFile(t.Context(), group, messaging.File{
		Name: "cat.mp4", Data: []byte("mp4"), MIME: "video/mp4", Video: &messaging.Video{Seconds: 7, Width: 640, Height: 360},
	})
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("sendVideo")
	if len(sent) != 1 || sent[0].fields["duration"] != "7" || sent[0].fields["width"] != "640" || sent[0].fields["height"] != "360" {
		t.Errorf("sent %v, want a video of 7 seconds and 640 by 360", sent)
	}
}

func TestSendImageTooLongForAPhoto(t *testing.T) {
	t.Parallel()

	service := connected(t)
	service.answer("sendPhoto", func(call) object {
		return refuse(http.StatusBadRequest, "Bad Request: PHOTO_INVALID_DIMENSIONS")
	})

	err := service.client.SendImage(t.Context(), group,
		messaging.Image{Data: []byte("png"), MIME: "image/png", Caption: strings.Repeat("a", 1030)})
	if err != nil {
		t.Fatal(err)
	}

	files, texts := service.sent("sendDocument"), service.sent("sendMessage")
	if len(files) != 1 || files[0].file != "image.png: png" || len(files[0].fields["caption"]) != 1024 {
		t.Errorf("sent the files %v, want the image", files)
	}

	if len(texts) != 1 || texts[0].fields["text"] != "aaaaaa" {
		t.Errorf("sent the texts %v, want the rest of the caption", texts)
	}
}

func TestSendPoll(t *testing.T) {
	t.Parallel()

	service := connected(t)

	err := service.client.SendPoll(t.Context(), group,
		messaging.Poll{Question: "When?", Options: []string{"Friday", "Saturday"}, Several: true})
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("sendPoll")
	if len(sent) != 1 {
		t.Fatalf("sent %d polls, want 1", len(sent))
	}

	fields := sent[0].fields
	if fields["question"] != "When?" || !strings.Contains(fields["options"], "Friday") ||
		!strings.Contains(fields["options"], "Saturday") ||
		fields["is_anonymous"] != "false" || fields["allows_multiple_answers"] != "true" {
		t.Errorf("sent the poll %v", fields)
	}
}

func TestReactUsesAnEmojiTelegramTakes(t *testing.T) {
	t.Parallel()

	service := connected(t)

	err := service.client.React(t.Context(), messaging.Message{ID: "7", Chat: group}, "✅")
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("setMessageReaction")
	if len(sent) != 1 || !strings.Contains(sent[0].fields["reaction"], "👍") || sent[0].fields["message_id"] != "7" {
		t.Errorf("sent %v, want 👍 on message 7", sent)
	}
}

func TestShowTyping(t *testing.T) {
	t.Parallel()

	service := connected(t)

	err := service.client.ShowTyping(t.Context(), group)
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("sendChatAction")
	if len(sent) != 1 || sent[0].fields["action"] != "typing" || sent[0].fields["chat_id"] != groupID {
		t.Errorf("sent %v, want typing in the group", sent)
	}
}

func TestConnectPublishesCommandsWhereTheyWork(t *testing.T) {
	t.Parallel()

	service := newService(t)
	service.client.OfferCommands([]messaging.CommandSpec{
		{Name: "help", Description: "List the commands", Typed: "!help"},
		{Name: "warn", Description: "Warn someone", Typed: "!warn", Scope: messaging.OnlyCommunity},
		{Name: "add-note", Description: "Save a note", Typed: "!add-note", Scope: messaging.OnlyDirect},
	})

	err := service.connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	sent := service.sent("setMyCommands")
	if len(sent) != 2 {
		t.Fatalf("published %d lists, want one for private chats and one for groups", len(sent))
	}

	private, groups := sent[0].fields, sent[1].fields
	if !strings.Contains(private["scope"], "all_private_chats") || !strings.Contains(private["commands"], "add_note") ||
		strings.Contains(private["commands"], "warn") {
		t.Errorf("published %v for private chats", private)
	}

	if !strings.Contains(groups["scope"], "all_group_chats") || !strings.Contains(groups["commands"], "warn") ||
		strings.Contains(groups["commands"], "add_note") {
		t.Errorf("published %v for groups", groups)
	}
}

func TestTheAccountIsThatOfTheToken(t *testing.T) {
	t.Parallel()

	client := connected(t).client

	want := []messaging.Account{{Service: "Telegram", Name: "Kit", Handle: "@kit_bot", Connected: true}}
	if accounts := client.Accounts(); !slices.Equal(accounts, want) {
		t.Errorf("Accounts() = %+v, want %+v", accounts, want)
	}
}

func TestSessionEnds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, description string
		code              int
		want              messaging.SessionEndReason
	}{
		{"revoked token", "Unauthorized", http.StatusUnauthorized, messaging.LoggedOut},
		{"second program", "Conflict: terminated by other getUpdates request", http.StatusConflict, messaging.Replaced},
		{"webhook", "Conflict: can't use getUpdates method while webhook is active", http.StatusConflict, messaging.Replaced},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			service := connected(t)
			service.answer("getUpdates", func(call) object { return refuse(test.code, test.description) })

			for {
				event := service.event()
				if _, dropped := event.(messaging.Disconnected); dropped {
					continue
				}

				ended, isEnd := event.(messaging.SessionEnded)
				if !isEnd || ended.Reason != test.want || ended.Remedy == "" {
					t.Errorf("got %+v, want the end %v with a remedy", event, test.want)
				}

				return
			}
		})
	}
}

func TestReconnects(t *testing.T) {
	t.Parallel()

	service := connected(t)
	service.answer("getUpdates", func(call) object { return refuse(http.StatusBadGateway, "Bad Gateway") })

	if event := service.event(); event != (messaging.Disconnected{}) {
		t.Fatalf("got %+v, want Disconnected", event)
	}

	service.answer("getUpdates", nil)

	if event := service.event(); event != (messaging.Connected{}) {
		t.Errorf("got %+v, want Connected", event)
	}
}

func TestConnectRefusesABadToken(t *testing.T) {
	t.Parallel()

	service := newService(t)
	service.answer("getMe", func(call) object { return refuse(http.StatusUnauthorized, "Unauthorized") })

	err := service.connect(t.Context())

	ended, isEnd := errors.AsType[*messaging.SessionEndedError](err)
	if !isEnd || ended.Reason != messaging.LoggedOut {
		t.Errorf("Connect = %v, want the end of the session", err)
	}
}

// The address of every request holds the token.
func TestErrorsDoNotShowTheToken(t *testing.T) {
	t.Parallel()

	service := newService(t)
	service.client.UseServer("http://127.0.0.1:1")

	err := service.connect(t.Context())
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("Connect = %v, want an error without the token", err)
	}
}

func TestParseAddresses(t *testing.T) {
	t.Parallel()

	platform := telegram.Platform()
	tests := []struct {
		name  string
		parse func(string) (messaging.Address, error)
		raw   string
		want  messaging.Address
	}{
		{"user", platform.ParseUser, " 11@telegram ", ana},
		{"bare user, which may be a phone number", platform.ParseUser, "51999999999", ""},
		{"group as a user", platform.ParseUser, string(group), ""},
		{"group", platform.ParseGroup, string(group), group},
		{"bare group", platform.ParseGroup, groupID, group},
		{"topic", platform.ParseGroup, "-1005:45", "-1005:45@telegram"},
		{"user as a group", platform.ParseGroup, string(ana), ""},
		{"other service", platform.ParseGroup, "123@g.us", ""},
	}

	for _, test := range tests {
		got, err := test.parse(test.raw)
		if got != test.want || (err == nil) != (test.want != "") {
			t.Errorf("%s: got %q, %v, want %q", test.name, got, err, test.want)
		}
	}
}
