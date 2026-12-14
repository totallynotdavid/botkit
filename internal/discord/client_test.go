package discord_test

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/messaging"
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

	if got.Quoted == nil || got.Quoted.Kind != messaging.MediaAudio || got.Quoted.MIME != "audio/ogg" {
		t.Errorf("quoted = %+v, want the voice message", got.Quoted)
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

func TestLongTextIsSentInPartsThatPingOnlyUsers(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)
	first, second := strings.Repeat("ñ", 1500), strings.Repeat("o", 1500)

	err := client.SendText(t.Context(), at(lobbyID), first+"\n"+second)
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

func TestStickersAudioAndSelfAddress(t *testing.T) {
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

	made := service.made()
	if len(made) != 2 {
		t.Fatalf("made %d calls, want 2", len(made))
	}

	if !strings.Contains(made[0].body, "sticker.webp") {
		t.Errorf("sticker call did not upload sticker.webp")
	}

	if !strings.Contains(made[1].body, "voice-message.ogg") {
		t.Errorf("audio call did not upload voice-message.ogg")
	}
}
