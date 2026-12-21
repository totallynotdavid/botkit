package discord_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/messaging"
)

const (
	asked     = "/webhooks/" + botID + "/made-up"
	firstText = "first"
)

// timeout declares an optional parameter before a required one.
func timeout() messaging.CommandSpec {
	return messaging.CommandSpec{
		Name: "timeout", Description: "Stop a member from writing", Typed: "!timeout", Scope: messaging.OnlyCommunity,
		Params: []messaging.Param{
			{Name: "note", Description: "A note"},
			{Name: "member", Description: "Who", Kind: messaging.Member, Required: true},
			{Name: "length", Description: "How long", Required: true, Choices: []string{"10m", "2h"}},
		},
	}
}

// pick is what Discord sends when user 3 runs /timeout in #general.
func pick(id string, options ...object) object {
	return object{
		"id": id, "application_id": botID, "type": 2, "version": 1, "token": "made-up", "guild_id": guildID,
		"channel": object{"id": lobbyID, "type": 0, "name": "general", "guild_id": guildID}, "channel_id": lobbyID,
		"member": object{
			"user":  object{"id": plain, "username": "user3", "global_name": "Ana"},
			"roles": []string{}, "nick": "Anita", "permissions": "0",
		},
		"data": object{"id": "77", "name": "timeout", "type": 1, "options": options},
	}
}

func TestOfferedCommandsBecomeSlashCommands(t *testing.T) {
	t.Parallel()

	service := serve(t)
	service.connect(t, timeout())

	made := service.made()
	if len(made) != 1 || made[0].method != "PUT" || made[0].path != "/applications/"+botID+"/commands" {
		t.Fatalf("made %+v, want only the commands published", made)
	}

	type choice struct {
		Value string `json:"value"`
	}

	type option struct {
		Name     string   `json:"name"`
		Type     int      `json:"type"`
		Required bool     `json:"required"`
		Choices  []choice `json:"choices"`
	}

	type published struct {
		Name     string   `json:"name"`
		Contexts []int    `json:"contexts"`
		Options  []option `json:"options"`
	}

	var got []published

	err := json.Unmarshal([]byte(made[0].body), &got)
	if err != nil {
		t.Fatal(err)
	}

	// Context 0 is a server, type 6 a user, and type 3 a text. Discord refuses
	// the whole list when a required option follows an optional one.
	want := []published{{Name: "timeout", Contexts: []int{0}, Options: []option{
		{Name: "member", Type: 6, Required: true},
		{Name: "length", Type: 3, Required: true, Choices: []choice{{"10m"}, {"2h"}}},
		{Name: "note", Type: 3},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("published %+v, want %+v", got, want)
	}
}

func TestASlashCommandArrivesAsTheTypedMessage(t *testing.T) {
	t.Parallel()

	service := serve(t)
	_, received := service.connect(t, timeout())

	service.dispatch("INTERACTION_CREATE", pick("50",
		object{"name": "member", "type": 6, "value": chief},
		object{"name": "length", "type": 3, "value": "2h"},
		object{"name": "note", "type": 3, "value": "be nice"},
	))

	got := await[messaging.MessageReceived](t, received).Message
	if want := "!timeout be nice <@" + chief + "> 2h"; got.Text != want {
		t.Errorf("text = %q, want %q", got.Text, want)
	}

	if got.User != at(plain) || got.Chat != at(lobbyID) || got.Community != at(guildID) || !got.Group {
		t.Errorf("message = %+v, want user 3 in the server's #general", got)
	}

	if got.PushName != "Anita" {
		t.Errorf("name = %q, want the server's nickname", got.PushName)
	}
}

func TestASlashCommandIsAnsweredInItsOwnMessage(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, received := service.connect(t, timeout())

	service.dispatch("INTERACTION_CREATE", pick("50"))

	msg := await[messaging.MessageReceived](t, received).Message

	reply := func(text string) error {
		_, err := client.ReplyText(t.Context(), msg, text)

		return err //nolint:wrapcheck // the test reads it.
	}

	// The mark replaces "thinking", and the one after an answer must not.
	for _, step := range []func() error{
		func() error { return client.React(t.Context(), msg, "❌") },
		func() error { return reply(firstText) },
		func() error { return reply("second") },
		func() error { return client.React(t.Context(), msg, "✅") },
	} {
		err := step()
		if err != nil {
			t.Fatal(err)
		}
	}

	want := []call{
		{"PUT", "/applications/" + botID + "/commands", "timeout"},
		{"POST", "/interactions/50/made-up/callback", `"type":5`},
		{"PATCH", asked + "/messages/@original", "❌"},
		{"PATCH", asked + "/messages/@original", firstText},
		{"POST", asked, "second"},
	}

	made := service.made()
	if !slices.EqualFunc(made, want, func(got, want call) bool {
		return got.method == want.method && got.path == want.path && strings.Contains(got.body, want.body)
	}) {
		t.Errorf("made %+v, want %+v", made, want)
	}
}

func TestAnOrdinaryMessageIsAnsweredInTheChannel(t *testing.T) {
	t.Parallel()

	service := serve(t)
	client, _ := service.connect(t)

	_, err := client.ReplyText(t.Context(), messaging.Message{ID: "10", Chat: at(lobbyID)}, "hi")
	if err != nil {
		t.Fatal(err)
	}

	// Nothing was offered, so this is also the only call: none published commands.
	made := service.made()
	if len(made) != 1 || made[0].path != "/channels/"+lobbyID+"/messages" {
		t.Errorf("made %+v, want one message in the channel", made)
	}
}
