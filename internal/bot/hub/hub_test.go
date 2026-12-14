package hub_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/bot/hub"
)

const (
	phone     bot.Address = "51999999999@s.whatsapp.net"
	elsewhere bot.Address = "1@elsewhere"
)

// rig is a hub over a phone account and a server, and the events it reported.
type rig struct {
	*hub.Hub

	phone  *fake.Client
	server *fake.Server
	events []bot.Event
}

func join(phoneAccount *fake.Client, server *fake.Server) *rig {
	onPhone := func(addr bot.Address) bool { return strings.HasSuffix(string(addr), "@s.whatsapp.net") }
	onServer := func(addr bot.Address) bool { return !strings.Contains(string(addr), "@") }

	return &rig{
		Hub: hub.New(slog.New(slog.DiscardHandler),
			hub.Link{Name: "Phone", Transport: phoneAccount, Owns: onPhone},
			hub.Link{Name: "Server", Transport: server, Owns: onServer},
		),
		phone:  phoneAccount,
		server: server,
	}
}

func (r *rig) record(evt bot.Event) { r.events = append(r.events, evt) }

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
	joined.phone.Deliver(bot.Message{Sender: phone, Text: "from the phone"})
	joined.server.Post(fake.Ana, fake.General, "from the server")

	for _, evt := range joined.events {
		msg, ok := evt.(bot.MessageReceived)
		if !ok {
			t.Fatalf("reported %T, want a message", evt)
		}

		err := errors.Join(
			joined.SendText(t.Context(), msg.Message.Chat, "re: "+msg.Message.Text),
			joined.React(t.Context(), msg.Message, "✅"),
		)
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

	err := joined.SendText(t.Context(), elsewhere, "hi")
	if !errors.Is(err, hub.ErrUnownedAddress) {
		t.Errorf("SendText(%s) = %v, want ErrUnownedAddress", elsewhere, err)
	}
}

// menu is a platform that shows commands and answers in a place of its own.
type menu struct {
	*fake.Client

	offered []bot.CommandSpec
	replies []string
}

func (m *menu) OfferCommands(specs []bot.CommandSpec) { m.offered = specs }

func (m *menu) ReplyText(_ context.Context, _ bot.Message, text string) error {
	m.replies = append(m.replies, text)

	return nil
}

func (*menu) ReplyImage(context.Context, bot.Message, bot.Image) error { return nil }

func TestAPlatformWithAMenuWorksBesideOneWithout(t *testing.T) {
	t.Parallel()

	withMenu, plain := &menu{Client: fake.New()}, fake.New()
	joined := hub.New(slog.New(slog.DiscardHandler),
		hub.Link{Name: "Menu", Transport: withMenu, Owns: func(addr bot.Address) bool { return addr == elsewhere }},
		hub.Link{Name: "Phone", Transport: plain, Owns: func(addr bot.Address) bool { return addr == phone }},
	)

	joined.OfferCommands([]bot.CommandSpec{{Name: "help"}})

	if len(withMenu.offered) != 1 {
		t.Errorf("offered %v, want the one command", withMenu.offered)
	}

	err := joined.Connect(t.Context(), func(bot.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	for _, chat := range []bot.Address{elsewhere, phone} {
		err = joined.ReplyText(t.Context(), bot.Message{Chat: chat}, "to "+string(chat))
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
}

// followed is a platform whose chats have followers elsewhere.
type followed struct {
	*fake.Client

	published []fake.Sent
}

func (f *followed) Publish(_ context.Context, to bot.Address, text string) error {
	f.published = append(f.published, fake.Sent{To: to, Text: text})

	return nil
}

func TestNewsReachesFollowersWhereAPlatformHasThem(t *testing.T) {
	t.Parallel()

	withFollowers, plain := &followed{Client: fake.New()}, fake.New()
	joined := hub.New(slog.New(slog.DiscardHandler),
		hub.Link{Name: "Followed", Transport: withFollowers, Owns: func(addr bot.Address) bool { return addr == elsewhere }},
		hub.Link{Name: "Plain", Transport: plain, Owns: func(addr bot.Address) bool { return addr == phone }},
	)

	err := joined.Connect(t.Context(), func(bot.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	for _, chat := range []bot.Address{elsewhere, phone} {
		err = bot.Publish(t.Context(), joined, chat, "news")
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
	media := &bot.Media{Kind: bot.MediaImage, Raw: []byte("a cat")}
	answered := &bot.Media{Kind: bot.MediaAudio, Raw: []byte("a meow")}
	joined.phone.Deliver(bot.Message{Sender: phone, Media: media, Quoted: answered})

	msg, ok := joined.events[0].(bot.MessageReceived)
	if !ok {
		t.Fatalf("reported %T, want a message", joined.events[0])
	}

	data, err := joined.Download(t.Context(), msg.Message.Media)
	if err != nil || string(data) != "a cat" {
		t.Errorf("Download() = %q, %v, want a cat", data, err)
	}

	data, err = joined.Download(t.Context(), msg.Message.Quoted)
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

	server, err := joined.CommunityOf(fake.Community)
	if err != nil {
		t.Fatal(err)
	}

	// What only the server's platform can do must be reachable through the hub.
	roles, ok := server.(bot.Roles)
	if !ok {
		t.Fatalf("CommunityOf(the server) is a %T without roles", server)
	}

	err = roles.GiveRole(t.Context(), fake.Community, fake.Ana, fake.Gamers)
	if err != nil {
		t.Fatal(err)
	}

	if held := joined.server.Members()[fake.Ana].Roles; !slices.Equal(held, []bot.Address{fake.Gamers}) {
		t.Errorf("Ana has roles %v, want %s", held, fake.Gamers)
	}

	_, err = joined.CommunityOf(phone)
	if !errors.Is(err, bot.ErrNoCommunity) {
		t.Errorf("CommunityOf(a phone) = %v, want ErrNoCommunity", err)
	}
}

func TestTheSessionEndsWithItsLastPlatform(t *testing.T) {
	t.Parallel()

	joined := connected(t)
	joined.phone.EndSession(bot.LoggedOut, "401")

	if len(joined.events) != 0 {
		t.Fatalf("reported %v while the server is still connected", joined.events)
	}

	joined.server.Post(fake.Ana, fake.General, "still here")
	joined.server.EndSession(bot.Replaced, "")

	want := bot.SessionEnded{Reason: bot.Replaced, Remedy: fake.Remedy}
	if len(joined.events) != 2 || joined.events[1] != want {
		t.Errorf("reported %v, want a message and %v", joined.events, want)
	}
}

func TestTheBotIsConnectedWhileOnePlatformIs(t *testing.T) {
	t.Parallel()

	joined := connected(t)
	joined.phone.Emit(bot.Connected{})
	joined.server.Emit(bot.Connected{})
	joined.phone.Emit(bot.Disconnected{})
	joined.server.Emit(bot.Disconnected{})
	joined.phone.Emit(bot.Connected{})

	want := []bot.Event{bot.Connected{}, bot.Disconnected{}, bot.Connected{}}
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
	if !errors.Is(err, bot.ErrAlreadyConnected) {
		t.Errorf("second Connect() = %v, want ErrAlreadyConnected", err)
	}

	joined.Disconnect()

	if joined.server.Connected() {
		t.Error("the server is connected after Disconnect")
	}
}

func TestConnectFailsWhenNoPlatformHasASession(t *testing.T) {
	t.Parallel()

	joined := join(fake.NewUnpaired(), &fake.Server{Client: fake.NewUnpaired()})

	end, ok := errors.AsType[*bot.SessionEndedError](joined.Connect(t.Context(), joined.record))
	if !ok || end.Reason != bot.NotPaired {
		t.Errorf("Connect() = %v, want NotPaired", end)
	}
}

func TestOneFailedConnectionDropsTheOthers(t *testing.T) {
	t.Parallel()

	joined := join(fake.New(), fake.NewServer())

	// The server is in use, so the hub cannot connect it.
	err := joined.server.Connect(t.Context(), func(bot.Event) {})
	if err != nil {
		t.Fatal(err)
	}

	err = joined.Connect(t.Context(), joined.record)
	if !errors.Is(err, bot.ErrAlreadyConnected) || !strings.Contains(err.Error(), "Server") {
		t.Errorf("Connect() = %v, want the Server to be already connected", err)
	}

	if joined.phone.Connected() {
		t.Error("the phone stayed connected")
	}
}
