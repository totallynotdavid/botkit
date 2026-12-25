package hub_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/internal/bot/hub"
	"github.com/risinghq/botkit/messaging"
)

const (
	phone     messaging.Address = "51999999999@s.whatsapp.net"
	elsewhere messaging.Address = "1@elsewhere"
)

// rig is a hub over a phone account and a server, and the events it reported.
type rig struct {
	*hub.Hub

	phone  *fake.Client
	server *fake.Server
	events []messaging.Event
}

func join(phoneAccount *fake.Client, server *fake.Server) *rig {
	onPhone := func(addr messaging.Address) bool { return strings.HasSuffix(string(addr), "@s.whatsapp.net") }
	onServer := func(addr messaging.Address) bool { return !strings.Contains(string(addr), "@") }

	return &rig{
		Hub: hub.New(slog.New(slog.DiscardHandler),
			hub.Link{Name: "Phone", Transport: phoneAccount, Owns: onPhone},
			hub.Link{Name: "Server", Transport: server, Owns: onServer},
		),
		phone:  phoneAccount,
		server: server,
	}
}

func (r *rig) record(evt messaging.Event) { r.events = append(r.events, evt) }

func connected(t *testing.T) *rig {
	t.Helper()

	joined := join(fake.New(), fake.NewServer())

	err := joined.Connect(t.Context(), joined.record)
	if err != nil {
		t.Fatal(err)
	}

	return joined
}

func TestAnAnswerGoesToThePlatformThatAsked(t *testing.T) {
	t.Parallel()

	joined := connected(t)
	joined.phone.Deliver(messaging.Message{Sender: phone, Text: "from the phone"})
	joined.server.Post(fake.Ana, fake.General, "from the server")

	for _, evt := range joined.events {
		msg, ok := evt.(messaging.MessageReceived)
		if !ok {
			t.Fatalf("reported %T, want a message", evt)
		}

		sent, sendErr := joined.SendText(t.Context(), msg.Message.Chat, "wait")
		_, editErr := joined.EditText(t.Context(), sent, "re: "+msg.Message.Text)

		err := errors.Join(sendErr, editErr, joined.React(t.Context(), msg.Message, "✅"))
		if err != nil {
			t.Fatal(err)
		}
	}

	for name, test := range map[string]struct {
		client *fake.Client
		want   fake.Sent
	}{
		"phone":  {joined.phone, fake.Sent{To: phone, Text: "re: from the phone"}},
		"server": {joined.server.Client, fake.Sent{To: fake.General, Text: "re: from the server"}},
	} {
		if got := test.client.Sent(); !slices.Equal(got, []fake.Sent{test.want}) {
			t.Errorf("%s sent %+v, want only %+v", name, got, test.want)
		}

		if got := test.client.Reactions(); len(got) != 1 || got[0].Chat != test.want.To {
			t.Errorf("%s reacted %+v, want once in %s", name, got, test.want.To)
		}
	}

	_, err := joined.SendText(t.Context(), elsewhere, "hi")
	if !errors.Is(err, hub.ErrUnownedAddress) {
		t.Errorf("SendText(%s) = %v, want ErrUnownedAddress", elsewhere, err)
	}
}

// menu is a platform that shows commands and answers in a place of its own.
type menu struct {
	*fake.Client

	offered []messaging.CommandSpec
	duties  messaging.Duties
	replies []string
}

func (m *menu) OfferCommands(specs []messaging.CommandSpec) { m.offered = specs }

func (m *menu) TakeDuties(duties messaging.Duties) { m.duties = duties }

func (m *menu) ReplyText(_ context.Context, _ messaging.Message, text string) (messaging.Sent, error) {
	m.replies = append(m.replies, text)

	return messaging.Sent{}, nil
}

func (*menu) ReplyImage(context.Context, messaging.Message, messaging.Image) error { return nil }

func TestAPlatformWithAMenuWorksBesideOneWithout(t *testing.T) {
	t.Parallel()

	withMenu, plain := &menu{Client: fake.New()}, fake.New()
	joined := hub.New(slog.New(slog.DiscardHandler),
		hub.Link{Name: "Menu", Transport: withMenu, Owns: func(addr messaging.Address) bool { return addr == elsewhere }},
		hub.Link{Name: "Phone", Transport: plain, Owns: func(addr messaging.Address) bool { return addr == phone }},
	)

	joined.OfferCommands([]messaging.CommandSpec{{Name: "help"}})

	if len(withMenu.offered) != 1 {
		t.Errorf("offered %v, want the one command", withMenu.offered)
	}

	joined.TakeDuties(messaging.Duties{InCommunities: true})

	if !withMenu.duties.InCommunities {
		t.Error("the platform that asks for permissions was not told the duties")
	}

	err := joined.Connect(t.Context(), func(messaging.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	for _, chat := range []messaging.Address{elsewhere, phone} {
		_, err = messaging.ReplyText(t.Context(), joined, messaging.Message{Chat: chat}, "to "+string(chat))
		if err != nil {
			t.Fatal(err)
		}
	}

	if want := []string{"to " + string(elsewhere)}; !slices.Equal(withMenu.replies, want) || len(withMenu.Sent()) != 0 {
		t.Errorf("menu platform replied %q and sent %v, want only %q replied", withMenu.replies, withMenu.Sent(), want)
	}

	if want := []fake.Sent{{To: phone, Text: "to " + string(phone)}}; !slices.Equal(plain.Sent(), want) {
		t.Errorf("phone sent %v, want %v", plain.Sent(), want)
	}

	// The hub sends no audio of its own, so this works only through the owner.
	err = messaging.ReplyAudio(t.Context(), joined, messaging.Message{Chat: phone}, messaging.Audio{})
	if err != nil {
		t.Errorf("ReplyAudio(a phone) = %v", err)
	}
}

// followed is a platform whose chats have followers elsewhere.
type followed struct {
	*fake.Client

	published []fake.Sent
}

func (f *followed) Publish(_ context.Context, to messaging.Address, text string) error {
	f.published = append(f.published, fake.Sent{To: to, Text: text})

	return nil
}

func TestNewsReachesFollowersWhereAPlatformHasThem(t *testing.T) {
	t.Parallel()

	withFollowers, plain := &followed{Client: fake.New()}, fake.New()
	joined := hub.New(slog.New(slog.DiscardHandler),
		hub.Link{Name: "Followed", Transport: withFollowers, Owns: func(addr messaging.Address) bool { return addr == elsewhere }},
		hub.Link{Name: "Plain", Transport: plain, Owns: func(addr messaging.Address) bool { return addr == phone }},
	)

	err := joined.Connect(t.Context(), func(messaging.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	for _, chat := range []messaging.Address{elsewhere, phone} {
		err = messaging.Publish(t.Context(), joined, chat, "news")
		if err != nil {
			t.Fatal(err)
		}
	}

	if want := []fake.Sent{{To: elsewhere, Text: "news"}}; !slices.Equal(withFollowers.published, want) {
		t.Errorf("published %v, want %v", withFollowers.published, want)
	}

	if want := []fake.Sent{{To: phone, Text: "news"}}; !slices.Equal(plain.Sent(), want) {
		t.Errorf("phone sent %v, want %v", plain.Sent(), want)
	}
}

func TestMediaIsDownloadedFromWhereItCame(t *testing.T) {
	t.Parallel()

	joined := connected(t)
	media := &messaging.Media{Kind: messaging.MediaImage, Raw: []byte("a cat")}
	answered := &messaging.Media{Kind: messaging.MediaAudio, Raw: []byte("a meow")}
	joined.phone.Deliver(messaging.Message{Sender: phone, Media: media, Quoted: &messaging.Quoted{Media: answered}})

	msg, ok := joined.events[0].(messaging.MessageReceived)
	if !ok {
		t.Fatalf("reported %T, want a message", joined.events[0])
	}

	data, err := joined.Download(t.Context(), msg.Message.Media)
	if err != nil || string(data) != "a cat" {
		t.Errorf("Download() = %q, %v, want a cat", data, err)
	}

	data, err = joined.Download(t.Context(), msg.Message.Quoted.Media)
	if err != nil || string(data) != "a meow" {
		t.Errorf("Download(quoted) = %q, %v, want a meow", data, err)
	}

	_, err = joined.Download(t.Context(), media)
	if !errors.Is(err, hub.ErrForeignMedia) {
		t.Errorf("Download(not from the hub) = %v, want ErrForeignMedia", err)
	}
}

func TestACommunityIsManagedOnItsOwnPlatform(t *testing.T) {
	t.Parallel()

	joined := connected(t)

	server, err := messaging.CommunityAt(joined, fake.Community)
	if err != nil {
		t.Fatal(err)
	}

	// What only the server's platform can do must be reachable through the hub.
	roles, ok := server.(messaging.Roles)
	if !ok {
		t.Fatalf("CommunityAt(the server) is a %T without roles", server)
	}

	err = roles.GiveRole(t.Context(), fake.Community, fake.Ana, fake.Gamers)
	if err != nil {
		t.Fatal(err)
	}

	if held := joined.server.Members()[fake.Ana].Roles; !slices.Equal(held, []messaging.Address{fake.Gamers}) {
		t.Errorf("Ana has roles %v, want %s", held, fake.Gamers)
	}

	_, err = messaging.CommunityAt(joined, phone)
	if !errors.Is(err, messaging.ErrNoCommunity) {
		t.Errorf("CommunityAt(a phone) = %v, want ErrNoCommunity", err)
	}
}

func TestTheSessionEndsWithItsLastPlatform(t *testing.T) {
	t.Parallel()

	joined := connected(t)
	joined.phone.EndSession(messaging.LoggedOut, "401")

	if len(joined.events) != 0 {
		t.Fatalf("reported %v while the server is still connected", joined.events)
	}

	joined.server.Post(fake.Ana, fake.General, "still here")
	joined.server.EndSession(messaging.Replaced, "")

	want := messaging.SessionEnded{Reason: messaging.Replaced, Remedy: fake.Remedy}
	if len(joined.events) != 2 || joined.events[1] != want {
		t.Errorf("reported %v, want a message and %v", joined.events, want)
	}
}

func TestTheBotIsConnectedWhileOnePlatformIs(t *testing.T) {
	t.Parallel()

	joined := connected(t)
	joined.phone.Emit(messaging.Connected{})
	joined.server.Emit(messaging.Connected{})
	joined.phone.Emit(messaging.Disconnected{})
	joined.server.Emit(messaging.Disconnected{})
	joined.phone.Emit(messaging.Connected{})

	want := []messaging.Event{messaging.Connected{}, messaging.Disconnected{}, messaging.Connected{}}
	if !slices.Equal(joined.events, want) {
		t.Errorf("reported %v, want %v", joined.events, want)
	}
}

func TestConnectGoesOnWithoutAnUnpairedPlatform(t *testing.T) {
	t.Parallel()

	joined := join(fake.NewUnpaired(), fake.NewServer())

	err := joined.Connect(t.Context(), joined.record)
	if err != nil {
		t.Fatal(err)
	}

	err = joined.Connect(t.Context(), joined.record)
	if !errors.Is(err, messaging.ErrAlreadyConnected) {
		t.Errorf("second Connect() = %v, want ErrAlreadyConnected", err)
	}

	accounts := joined.Accounts()
	if len(accounts) != 2 || accounts[0].Connected || accounts[0].Remedy != fake.Remedy ||
		!accounts[1].Connected || accounts[1].Remedy != "" {
		t.Errorf("Accounts() = %+v, want the first with its remedy and the second connected", accounts)
	}

	joined.Disconnect()

	if joined.server.Connected() {
		t.Error("the server is connected after Disconnect")
	}
}

func TestConnectFailsWhenNoPlatformHasASession(t *testing.T) {
	t.Parallel()

	joined := join(fake.NewUnpaired(), &fake.Server{Client: fake.NewUnpaired()})

	end, ok := errors.AsType[*messaging.SessionEndedError](joined.Connect(t.Context(), joined.record))
	if !ok || end.Reason != messaging.NotPaired {
		t.Errorf("Connect() = %v, want NotPaired", end)
	}
}

func TestOneFailedConnectionDropsTheOthers(t *testing.T) {
	t.Parallel()

	joined := join(fake.New(), fake.NewServer())

	// The server is in use, so the hub cannot connect it.
	err := joined.server.Connect(t.Context(), func(messaging.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	err = joined.Connect(t.Context(), joined.record)
	if !errors.Is(err, messaging.ErrAlreadyConnected) || !strings.Contains(err.Error(), "Server") {
		t.Errorf("Connect() = %v, want the Server to be already connected", err)
	}

	if joined.phone.Connected() {
		t.Error("the phone stayed connected")
	}
}
