package tickets_test

import (
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/tickets"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	owner  = "owner"
	ana    = "ana"
	luis   = "luis"
	ticket = "ticket-1"
)

func helpdesk() botkit.Bot {
	return botkit.Bot{
		Name: "helpdesk", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{tickets.New},
	}
}

// desk is a server with the button posted, and it returns that message.
func desk(t *testing.T) (*botkittest.Room, botkittest.Message) {
	t.Helper()

	room := botkittest.NewServer(t, helpdesk())

	return room, room.Write(owner, "!desk").Messages[0]
}

func TestTheButtonOpensAPrivateChannel(t *testing.T) {
	t.Parallel()

	room, panel := desk(t)

	opened := room.Tap(ana, panel, "Open a ticket")
	if !strings.Contains(opened.Text(), "Your ticket is #"+ticket) {
		t.Fatalf("ana pressed the button and got %q", opened.Text())
	}

	greeting := opened.Messages[0]
	if greeting.To != ticket || greeting.Text != "ana opened this ticket." {
		t.Errorf("greeting = %+v, want one in the ticket", greeting)
	}

	for member, want := range map[string]bool{ana: true, owner: true, luis: false} {
		if got := room.Sees(member, ticket); got != want {
			t.Errorf("%s sees the ticket: %t, want %t", member, got, want)
		}
	}

	if again := room.Tap(ana, panel, "Open a ticket"); !strings.Contains(again.Text(), "You have a ticket open") {
		t.Errorf("a second ticket was answered with %q", again.Text())
	}
}

func TestOneOfTheStaffClaimsATicket(t *testing.T) {
	t.Parallel()

	room, _ := desk(t)
	greeting := room.Write(ana, "!ticket my order is late").Messages[0]

	if greeting.Text != "ana opened this ticket: my order is late" {
		t.Errorf("greeting = %q", greeting.Text)
	}

	if got := room.Tap(ana, greeting, "Claim"); !strings.Contains(got.Text(), "your own ticket") {
		t.Errorf("ana claimed her own ticket and got %q", got.Text())
	}

	if got := room.Tap(owner, greeting, "Claim"); got.Text() != "owner takes this ticket." {
		t.Errorf("the claim said %q", got.Text())
	}

	if got := room.In(ticket).Write(owner, "!claim"); !strings.Contains(got.Text(), "owner has this one") {
		t.Errorf("a second claim said %q", got.Text())
	}

	if got := room.Write(owner, "!close"); !strings.Contains(got.Text(), "Write that in a ticket") {
		t.Errorf("!close outside a ticket said %q", got.Text())
	}
}

func TestClosingSendsTheTranscriptAndDeletesTheChannel(t *testing.T) {
	t.Parallel()

	room, panel := desk(t)
	room.Write(owner, "!desklog #mod-log")

	greeting := room.Tap(ana, panel, "Open a ticket").Messages[0]
	room.In(ticket).Write(ana, "my order is late")
	room.In(ticket).Write(owner, "looking")

	closed := room.Tap(ana, greeting, "Close")
	if len(closed.Messages) != 1 || closed.Messages[0].To != "mod-log" || closed.Messages[0].File == nil {
		t.Fatalf("closing sent %+v, want one file in the log", closed.Messages)
	}

	file := closed.Messages[0].File
	if file.Caption != "Ticket 1, closed by ana." {
		t.Errorf("caption = %q", file.Caption)
	}

	ordered := "ana: my order is late\n"
	if got := string(file.Data); !strings.Contains(got, ordered) || !strings.HasSuffix(got, "owner: looking\n") {
		t.Errorf("transcript = %q", got)
	}

	if room.Sees(ana, ticket) {
		t.Error("the channel is still there")
	}

	if next := room.Tap(ana, panel, "Open a ticket"); !strings.Contains(next.Text(), "#ticket-2") {
		t.Errorf("after closing, ana got %q", next.Text())
	}
}
