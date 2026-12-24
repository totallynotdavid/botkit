package discord_test

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/messaging"
)

func TestWhatMembersWriteIsReceived(t *testing.T) {
	t.Parallel()

	service := serve(t)
	_, received := service.connect(t)

	with := func(text string, change object) object {
		sent := message("7", text)
		maps.Copy(sent, change)

		return sent
	}

	// None of these is something a member wrote to be read.
	service.dispatch("MESSAGE_CREATE", with("from a bot", object{"author": object{"id": "8", "username": "b", "bot": true}}))
	service.dispatch("MESSAGE_CREATE", with("from a webhook", object{"webhook_id": "9"}))
	service.dispatch("MESSAGE_CREATE", with("a pin", object{"type": 6}))
	service.dispatch("MESSAGE_CREATE", with("", nil))
	service.dispatch("MESSAGE_CREATE", message("10", "hello"))

	want := messaging.Message{
		ID: "10", Chat: at(lobbyID), Sender: at(plain), User: at(plain), PushName: "Anita", Text: "hello", Group: true,
		Account: "user3 on Discord", Community: at(guildID), Time: time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC),
	}

	got := await[messaging.MessageReceived](t, received).Message
	if !got.Time.Equal(want.Time) {
		t.Errorf("time = %s, want %s", got.Time, want.Time)
	}

	got.Time = want.Time
	if got != want {
		t.Errorf("message = %+v, want %+v", got, want)
	}
}

func TestAMessageForTheBotIsTold(t *testing.T) {
	t.Parallel()

	service := serve(t)
	_, received := service.connect(t)

	answered := func(author string) object {
		original := message("7", "It rains.")
		original["author"] = object{"id": author, "username": "someone"}

		reply := message("10", "why?")
		reply["type"] = 19
		reply["referenced_message"] = original

		return reply
	}

	for _, test := range []struct {
		name   string
		sent   object
		forBot bool
		rest   string
		quoted string
	}{
		{"a tag", message("10", "<@"+botID+"> hello"), true, "hello", ""},
		{"a tag from an older client", message("10", "hello <@!"+botID+">"), true, "hello", ""},
		{"a tag of someone else", message("10", "<@"+mod+"> hello"), false, "<@" + mod + "> hello", ""},
		{"a reply to the bot", answered(botID), true, "why?", "It rains."},
		{"a reply to someone else", answered(mod), false, "why?", "It rains."},
	} {
		service.dispatch("MESSAGE_CREATE", test.sent)

		got := await[messaging.MessageReceived](t, received).Message
		if got.ForBot() != test.forBot || got.WithoutTag() != test.rest {
			t.Errorf("%s: for the bot = %t, text %q; want %t, %q", test.name, got.ForBot(), got.WithoutTag(), test.forBot, test.rest)
		}

		if test.quoted != "" && (got.Quoted == nil || got.Quoted.ID != "7" || got.Quoted.Text != test.quoted) {
			t.Errorf("%s: quoted = %+v, want message 7 with %q", test.name, got.Quoted, test.quoted)
		}
	}
}

func TestAReplyCarriesTheVoiceMessageItAnswers(t *testing.T) {
	t.Parallel()

	service := serve(t)
	_, received := service.connect(t)

	voice := message("7", "")
	voice["attachments"] = []object{{
		"id": "5", "filename": "voice-message.ogg", "content_type": "audio/ogg", "size": 3,
		"url": "https://cdn.discordapp.com/voice-message.ogg", "proxy_url": "https://media.discordapp.net/voice-message.ogg",
	}}

	reply := message("10", "!transcribe")
	reply["type"] = 19
	reply["referenced_message"] = voice
	service.dispatch("MESSAGE_CREATE", reply)

	got := await[messaging.MessageReceived](t, received).Message
	if got.Media != nil {
		t.Errorf("media = %+v, want none of its own", got.Media)
	}

	if got.QuotedMedia() == nil || got.QuotedMedia().Kind != messaging.MediaAudio || got.QuotedMedia().MIME != "audio/ogg" {
		t.Errorf("quoted = %+v, want the voice message", got.Quoted)
	}
}

func TestAStickerIsReceivedAsMedia(t *testing.T) {
	t.Parallel()

	service := serve(t)
	_, received := service.connect(t)

	for format, mime := range map[int]string{1: "image/png", 3: "application/json", 4: "image/gif"} {
		sent := message("7", "")
		sent["sticker_items"] = []object{{"id": "5", "name": "wave", "format_type": format}}
		service.dispatch("MESSAGE_CREATE", sent)

		got := await[messaging.MessageReceived](t, received).Message.Media
		if got == nil || got.Kind != messaging.MediaSticker || got.MIME != mime {
			t.Errorf("format %d: media = %+v, want a sticker of type %s", format, got, mime)
		}
	}
}

func TestPeopleWhoJoinAreReportedAndBotsAreNot(t *testing.T) {
	t.Parallel()

	service := serve(t)
	_, received := service.connect(t)

	for _, user := range []object{{"id": "8", "username": "robot", "bot": true}, {"id": "9", "username": "rosa"}} {
		service.dispatch("GUILD_MEMBER_ADD", object{"guild_id": guildID, "user": user, "roles": []string{}})
	}

	want := messaging.MemberJoined{Community: at(guildID), Lobby: at(lobbyID), User: at("9"), Name: "rosa", Mention: "<@9>"}
	if got := await[messaging.MemberJoined](t, received); got != want {
		t.Errorf("joined = %+v, want %+v", got, want)
	}
}

func TestADroppedConnectionIsReportedAndComesBack(t *testing.T) {
	t.Parallel()

	service := serve(t)
	_, received := service.connect(t)

	service.drop()
	await[messaging.Disconnected](t, received)
	await[messaging.Connected](t, received)
}

func TestOnlyAnAddressOnItsOwnShowsAPreview(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	_, err := client.SendText(t.Context(), at(lobbyID),
		"[a](https://a.example/x) https://b.example `[c](https://c.example)`\n```\n[d](https://d.example)\n```")
	if err != nil {
		t.Fatal(err)
	}

	var sent struct {
		Content string `json:"content"`
	}

	err = json.Unmarshal([]byte(service.made()[0].body), &sent)
	if err != nil {
		t.Fatal(err)
	}

	want := "[a](<https://a.example/x>) https://b.example `[c](https://c.example)`\n```\n[d](https://d.example)\n```"
	if sent.Content != want {
		t.Errorf("sent %q, want %q", sent.Content, want)
	}
}

func TestLongTextIsSentInPartsThatPingOnlyUsers(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)
	first, second := strings.Repeat("ñ", 1500), strings.Repeat("o", 1500)

	_, err := client.SendText(t.Context(), at(lobbyID), first+"\n"+second)
	if err != nil {
		t.Fatal(err)
	}

	made := service.made()
	if len(made) != 2 {
		t.Fatalf("made %d calls, want 2", len(made))
	}

	for part, want := range []string{first, second} {
		var sent struct {
			Content  string `json:"content"`
			Mentions struct {
				Parse []string `json:"parse"`
			} `json:"allowed_mentions"` //nolint:tagliatelle // Discord's name.
		}

		err = json.Unmarshal([]byte(made[part].body), &sent)
		if err != nil {
			t.Fatal(err)
		}

		if sent.Content != want {
			t.Errorf("part %d has %d bytes, want %d", part, len(sent.Content), len(want))
		}

		if len(sent.Mentions.Parse) != 1 || sent.Mentions.Parse[0] != "users" {
			t.Errorf("part %d pings %v, want users only", part, sent.Mentions.Parse)
		}
	}
}

// An answer that grows as it is written may outgrow its message, or shrink back.
func TestAnEditedTextKeepsItsMessages(t *testing.T) {
	t.Parallel()

	first, second := strings.Repeat("a", 1500), strings.Repeat("b", 1500)
	messages := "/channels/" + lobbyID + "/messages"

	for name, test := range map[string]struct {
		before []string
		text   string
		calls  []string
		after  []string
	}{
		"same length": {
			[]string{"11"}, first, []string{"PATCH " + messages + "/11"}, []string{"11"},
		},
		"longer": {
			[]string{"11"},
			first + "\n" + second,
			[]string{"PATCH " + messages + "/11", "POST " + messages},
			[]string{"11", "1"},
		},
		"shorter": {
			[]string{"11", "12"},
			first,
			[]string{"PATCH " + messages + "/11", "DELETE " + messages + "/12"},
			[]string{"11"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service := serve(t)
			client, _ := service.connect(t)

			edited, err := client.EditText(t.Context(), messaging.Sent{Chat: at(lobbyID), IDs: test.before}, test.text)
			if err != nil {
				t.Fatal(err)
			}

			if edited.Chat != at(lobbyID) || !slices.Equal(edited.IDs, test.after) {
				t.Errorf("EditText() = %+v, want messages %v", edited, test.after)
			}

			made := service.made()
			calls := make([]string, 0, len(made))

			for _, one := range made {
				calls = append(calls, one.method+" "+one.path)
			}

			if !slices.Equal(calls, test.calls) {
				t.Errorf("made %v, want %v", calls, test.calls)
			}
		})
	}
}

func TestShowTyping(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	err := client.ShowTyping(t.Context(), at(lobbyID))
	if err != nil {
		t.Fatal(err)
	}

	made := service.made()
	if len(made) != 1 || made[0].method != "POST" || made[0].path != "/channels/"+lobbyID+"/typing" {
		t.Errorf("made %+v, want one typing sign in the channel", made)
	}
}

func TestANewReactionReplacesTheOneBefore(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)
	msg := messaging.Message{ID: "10", Chat: at(lobbyID)}

	for _, emoji := range []string{"⏳", "✅"} {
		err := client.React(t.Context(), msg, emoji)
		if err != nil {
			t.Fatal(err)
		}
	}

	path := "/channels/" + lobbyID + "/messages/10/reactions/"
	want := []call{
		{method: "PUT", path: path + "⏳/@me"},
		{method: "PUT", path: path + "✅/@me"},
		{method: "DELETE", path: path + "⏳/@me"},
	}

	made := service.made()
	if len(made) != len(want) {
		t.Fatalf("made %+v, want %+v", made, want)
	}

	for i := range want {
		if made[i].method != want[i].method || made[i].path != want[i].path {
			t.Errorf("call %d = %+v, want %+v", i, made[i], want[i])
		}
	}
}

func TestASessionDiscordRefusesEndsWithItsRemedy(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		token   string
		rejects int
		reason  messaging.SessionEndReason
		remedy  string
	}{
		"no token":        {"", 0, messaging.NotPaired, discord.KeyToken},
		"malformed token": {"nonsense", 0, messaging.LoggedOut, discord.KeyToken},
		"revoked token":   {validToken, 4004, messaging.LoggedOut, discord.KeyToken},
		"intents are off": {validToken, 4014, messaging.Refused, "Message Content"},
		"old API version": {validToken, 4012, messaging.Outdated, "update botkit"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service := serve(t)
			service.rejects = test.rejects
			client, handle, _ := service.client(test.token)

			err := client.Connect(t.Context(), handle)

			ended, ok := errors.AsType[*messaging.SessionEndedError](err)
			if !ok || ended.Reason != test.reason || !strings.Contains(ended.Remedy, test.remedy) {
				t.Errorf("Connect() = %#v, want it to end as %s with %q", err, test.reason, test.remedy)
			}
		})
	}
}

func TestSendPoll(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	err := client.SendPoll(t.Context(), at(lobbyID),
		messaging.Poll{Question: "When?", Options: []string{"Friday", "Saturday"}, Several: true})
	if err != nil {
		t.Fatal(err)
	}

	made := service.made()
	if len(made) != 1 {
		t.Fatalf("made %d calls, want 1", len(made))
	}

	for _, want := range []string{
		`"question":{"text":"When?"`, `"text":"Friday"`, `"text":"Saturday"`, `"duration":168`, `"allow_multiselect":true`,
	} {
		if !strings.Contains(made[0].body, want) {
			t.Errorf("sent %s, want %s in it", made[0].body, want)
		}
	}
}

func TestStickersAudioFilesAndSelfAddress(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	if got := client.SelfAddress(); got == "" {
		t.Error("SelfAddress() = empty when connected, want bot address")
	}

	err := client.SendSticker(t.Context(), at(lobbyID), messaging.Sticker{Data: []byte("webp")})
	if err != nil {
		t.Fatalf("SendSticker() error = %v", err)
	}

	err = client.SendAudio(t.Context(), at(lobbyID), messaging.Audio{
		Data: []byte("ogg"), MIME: "audio/ogg; codecs=opus", VoiceNote: true, Seconds: 2,
	})
	if err != nil {
		t.Fatalf("SendAudio() error = %v", err)
	}

	err = client.SendFile(t.Context(), at(lobbyID), messaging.File{
		Name: "report.pdf", Data: []byte("pdf"), MIME: "application/pdf", Caption: "Here it is",
	})
	if err != nil {
		t.Fatalf("SendFile() error = %v", err)
	}

	made := service.made()
	if len(made) != 3 {
		t.Fatalf("made %d calls, want 3", len(made))
	}

	if !strings.Contains(made[2].body, "report.pdf") || !strings.Contains(made[2].body, "Here it is") {
		t.Errorf("file call sent %s, want report.pdf and its caption", made[2].body)
	}

	if !strings.Contains(made[0].body, "sticker.webp") {
		t.Errorf("sticker call did not upload sticker.webp")
	}

	if !strings.Contains(made[1].body, "voice-message.ogg") {
		t.Errorf("audio call did not upload voice-message.ogg")
	}
}
