package community_test

import (
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/bot/hub"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	anaPhone  messaging.Address = "51900000001@phone"
	evePhone  messaging.Address = "51900000002@phone"
	anaDirect messaging.Address = "direct-with-ana"

	confirm  = "!link confirm"
	accounts = "!accounts"
)

var codeInReply = regexp.MustCompile("!link ([A-Z2-7]{8})`")

// tracked is a hub that counts the bot's work on one of its platforms, so the
// tests can wait for it.
type tracked struct {
	*hub.Hub

	work *fake.Client
}

func (h *tracked) BeginWork() { h.work.BeginWork() }
func (h *tracked) EndWork()   { h.work.EndWork() }

// pair is the bot running on a server and on a phone service at once.
type pair struct {
	*room

	phone *fake.Client
}

func openPair(t *testing.T) *pair {
	t.Helper()

	server, phone := fake.NewServer(), fake.New()
	onPhone := func(addr messaging.Address) bool { return strings.HasSuffix(string(addr), "@phone") }
	joined := hub.New(slog.New(slog.DiscardHandler),
		hub.Link{Name: "Server", Transport: server, Owns: func(addr messaging.Address) bool { return !onPhone(addr) }},
		hub.Link{Name: "Phone", Transport: phone, Owns: onPhone},
	)

	chat := run(t, server, &tracked{Hub: joined, work: server.Client}, nil, nil)

	err := phone.WaitConnected(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return &pair{room: chat, phone: phone}
}

// ana writes to the bot in private on the server, and phones from a phone.
func (p *pair) ana(t *testing.T, text string) answer {
	t.Helper()

	return p.tell(t, p.Client, messaging.Message{Sender: fake.Ana, Chat: anaDirect, Account: "ana on Server", Text: text})
}

func (p *pair) phones(t *testing.T, from messaging.Address, text string) answer {
	t.Helper()

	return p.tell(t, p.phone, messaging.Message{Sender: from, Account: string(from), Text: text})
}

func (p *pair) tell(t *testing.T, client *fake.Client, msg messaging.Message) answer {
	t.Helper()

	before := len(client.Sent())
	msg = client.Deliver(msg)

	p.settle(t)

	got := answer{replies: client.Sent()[before:]}

	for _, reaction := range client.Reactions() {
		if reaction.MessageID == msg.ID {
			got.reaction = reaction.Emoji
		}
	}

	return got
}

// text is everything the bot wrote in the answer.
func (a answer) text() string {
	var all strings.Builder
	for _, reply := range a.replies {
		all.WriteString(reply.Text + "\n")
	}

	return all.String()
}

func code(t *testing.T, got answer) string {
	t.Helper()

	found := codeInReply.FindStringSubmatch(got.text())
	if found == nil {
		t.Fatalf("!link got %+v, want a code", got)
	}

	return found[1]
}

func wantText(t *testing.T, what string, got answer, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(got.text(), part) {
			t.Errorf("%s got %+v, want %q in the reply", what, got, part)
		}
	}
}

func TestAPersonLinksAccountsOnTwoServicesAndUndoesIt(t *testing.T) {
	t.Parallel()

	chat := openPair(t)
	issued := code(t, chat.ana(t, "!link"))

	wantText(t, "the code", chat.phones(t, anaPhone, "!link "+strings.ToLower(issued)), "ana on Server", confirm)
	wantText(t, "accounts before confirming", chat.ana(t, accounts), "not linked")

	before := len(chat.Sent())
	wantText(t, "confirm", chat.phones(t, anaPhone, confirm), "ana on Server")

	notice := chat.Sent()[before:]
	if len(notice) != 1 || notice[0].To != anaDirect || !strings.Contains(notice[0].Text, string(anaPhone)) {
		t.Errorf("the account that asked for the code was told %+v, want %s named in %s", notice, anaPhone, anaDirect)
	}

	wantText(t, "accounts on the server", chat.ana(t, accounts),
		"1. ana on Server (this one)\n", "2. "+string(anaPhone)+"\n")
	wantText(t, "accounts on the phone", chat.phones(t, anaPhone, accounts), "2. "+string(anaPhone)+" (this one)")

	chat.ana(t, "!unlink 2")
	wantText(t, "accounts after unlinking the phone", chat.phones(t, anaPhone, accounts), "not linked")
	wantText(t, "accounts of the one left", chat.ana(t, accounts), "not linked")
}

func TestLinkingAThirdAccountJoinsItToTheOtherTwo(t *testing.T) {
	t.Parallel()

	chat := openPair(t)

	for _, phone := range []messaging.Address{anaPhone, evePhone} {
		// The new account asks for the code, so the one with a person confirms.
		chat.ana(t, "!link "+code(t, chat.phones(t, phone, "!link")))
		chat.ana(t, confirm)
	}

	wantText(t, "accounts", chat.phones(t, anaPhone, accounts), "ana on Server", string(anaPhone), string(evePhone))
}

func TestNothingIsLinkedWithoutAValidCode(t *testing.T) {
	t.Parallel()

	for name, attempt := range map[string]func(t *testing.T, chat *pair){
		"a made-up code": func(t *testing.T, chat *pair) {
			t.Helper()
			chat.ana(t, "!link")
			chat.phones(t, evePhone, "!link AAAAAAAA")
		},
		"a replaced code": func(t *testing.T, chat *pair) {
			t.Helper()

			old := code(t, chat.ana(t, "!link"))
			chat.ana(t, "!link")
			chat.phones(t, evePhone, "!link "+old)
		},
		"an expired code": func(t *testing.T, chat *pair) {
			t.Helper()

			issued := code(t, chat.tell(t, chat.Client, messaging.Message{
				Sender: fake.Ana, Chat: anaDirect, Text: "!link", Time: time.Now().Add(-time.Hour),
			}))
			chat.phones(t, evePhone, "!link "+issued)
		},
		"a code someone else claimed last": func(t *testing.T, chat *pair) {
			t.Helper()

			issued := code(t, chat.ana(t, "!link"))
			chat.phones(t, evePhone, "!link "+issued)
			chat.phones(t, anaPhone, "!link "+issued)
		},
		"their own code": func(t *testing.T, chat *pair) {
			t.Helper()
			chat.phones(t, evePhone, "!link "+code(t, chat.phones(t, evePhone, "!link")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			chat := openPair(t)
			attempt(t, chat)

			if got := chat.phones(t, evePhone, confirm); got.reaction != refused && got.reaction != failed {
				t.Errorf("confirm got %+v, want it refused", got)
			}

			wantText(t, "accounts", chat.phones(t, evePhone, accounts), "not linked")
		})
	}
}

func TestACodeIsNotHandedOutInAGroup(t *testing.T) {
	t.Parallel()

	chat := openPair(t)

	got := chat.says(t, fake.Ana, "!link")
	wantText(t, "!link in a group", got, "direct message")

	if codeInReply.MatchString(got.text()) {
		t.Errorf("the group was shown a code: %+v", got)
	}
}
