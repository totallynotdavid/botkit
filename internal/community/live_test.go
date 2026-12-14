//go:build live

package community_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/discord"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	discordAPI = "https://discord.com/api/v10"
	// sendMessages is Discord's bit for the Send Messages permission.
	sendMessages = 1 << 11
)

var channelInReply = regexp.MustCompile(`<#(\d+)>`)

// TestLiveDiscordPlaces makes places in a real server with the bot's commands,
// reads them back from Discord, and deletes them.
func TestLiveDiscordPlaces(t *testing.T) { //nolint:paralleltest // One bot account holds one connection.
	server := openLive(t)

	talk := server.create(t, "channel", "talk")
	if server.readOnly(t, talk) {
		t.Error("members cannot write in the channel")
	}

	news := server.create(t, "announcements", "news")
	if !server.readOnly(t, news) {
		t.Error("members can write in the channel for announcements")
	}

	err := server.SendText(t.Context(), liveAddress(news), "Only the bot and the admins write here.")
	if err != nil {
		t.Errorf("the bot cannot write in the channel for announcements: %v", err)
	}

	for _, place := range []string{talk, news} {
		warning := server.says(t, "!delete <#"+place+">")
		if !strings.Contains(warning, "cannot be undone") || !server.exists(t, place) {
			t.Fatalf("!delete got %q, want a warning and the channel still there", warning)
		}

		server.says(t, deleteConfirm)

		if server.exists(t, place) {
			t.Errorf("channel %s is still there after its deletion", place)
		}
	}
}

// liveServer is the bot running in a real server. It reads Discord's own answers
// and not the bot's copy of them. Discord lets no program write as a person, so
// the bot's account posts each command and the bot is told that the server's
// owner wrote it. It hears nothing that people write there meanwhile.
type liveServer struct {
	*discord.Client

	token, guild, owner string
	// chat is the channel of this run, and run ends the names of all its channels.
	chat, run string
	handle    chan func(messaging.Event)
	hears     func(messaging.Event)
	work      sync.WaitGroup
}

func (s *liveServer) BeginWork() { s.work.Add(1) }
func (s *liveServer) EndWork()   { s.work.Done() }

func (s *liveServer) Connect(ctx context.Context, handle func(messaging.Event)) error {
	return s.Client.Connect(ctx, func(event messaging.Event) { //nolint:wrapcheck // The client already says what failed.
		if _, connected := event.(messaging.Connected); connected {
			handle(event)

			select {
			case s.handle <- handle:
			default: // A later connection has the same handle.
			}
		}
	})
}

func openLive(t *testing.T) *liveServer {
	t.Helper()

	token := liveSetting(t, discord.KeyToken)
	server := &liveServer{
		Client: discord.New(token, slog.New(slog.DiscardHandler)),
		token:  token,
		guild:  liveSetting(t, "DISCORD_TEST_SERVER"),
		run:    "live-" + strconv.FormatInt(time.Now().UnixMilli(), 36),
		handle: make(chan func(messaging.Event), 1),
	}

	var guild struct {
		Owner string `json:"owner_id"` //nolint:tagliatelle // Discord's name.
	}

	server.read(t, "/guilds/"+server.guild, &guild)
	server.owner = guild.Owner

	t.Cleanup(func() { server.sweep(t) })
	startBot(t, newDatabase(t), server, nil, nil)

	select {
	case server.hears = <-server.handle:
	case <-time.After(time.Minute):
		t.Fatal("the bot did not connect to Discord in a minute")
	}

	server.awaitGuild(t)

	made, err := server.CreateChat(
		t.Context(), liveAddress(server.guild), liveAddress(server.owner), messaging.ChatSpec{Name: "commands-" + server.run},
	)
	if err != nil {
		t.Fatal(err)
	}

	server.chat = strings.TrimSuffix(string(made.Address), "@discord")

	return server
}

func liveSetting(t *testing.T, name string) string {
	t.Helper()

	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("%s is not set. .github/contributing.md says what the live check needs.", name)
	}

	return value
}

func liveAddress(id string) messaging.Address { return messaging.Address(id + "@discord") }

// awaitGuild waits for Discord to send the server, which it does some time after
// it accepts the connection.
func (s *liveServer) awaitGuild(t *testing.T) {
	t.Helper()

	again := time.NewTicker(100 * time.Millisecond)
	defer again.Stop()

	deadline := time.After(time.Minute)

	for {
		_, err := s.CommunityName(t.Context(), liveAddress(s.guild))
		if err == nil {
			return
		}

		select {
		case <-again.C:
		case <-deadline:
			t.Fatalf("Discord did not send the server in a minute: %v", err)
		}
	}
}

// create makes a place with the bot's command and returns its ID.
func (s *liveServer) create(t *testing.T, kind, name string) string {
	t.Helper()

	name += "-" + s.run

	found := channelInReply.FindStringSubmatch(s.says(t, "!create "+kind+" "+name))
	if found == nil {
		t.Fatalf("!create %s did not answer with the channel", kind)
	}

	var channel struct {
		Name string `json:"name"`
	}

	s.read(t, "/channels/"+found[1], &channel)

	if channel.Name != name {
		t.Errorf("the channel is named %q, want %q", channel.Name, name)
	}

	return found[1]
}

// readOnly tells whether Discord keeps @everyone from writing in a channel.
func (s *liveServer) readOnly(t *testing.T, place string) bool {
	t.Helper()

	var channel struct {
		Rules []struct {
			ID   string `json:"id"`
			Deny uint64 `json:"deny,string"`
		} `json:"permission_overwrites"` //nolint:tagliatelle // Discord's name.
	}

	s.read(t, "/channels/"+place, &channel)

	for _, rule := range channel.Rules {
		// The role with the server's own ID is @everyone.
		if rule.ID == s.guild {
			return rule.Deny&sendMessages != 0
		}
	}

	return false
}

// says runs a command that must succeed and returns what the bot answered.
func (s *liveServer) says(t *testing.T, text string) string {
	t.Helper()

	type reaction struct {
		Mine  bool `json:"me"`
		Emoji struct {
			Name string `json:"name"`
		} `json:"emoji"`
	}

	type message struct {
		ID        string     `json:"id"`
		Content   string     `json:"content"`
		Reactions []reaction `json:"reactions"`
	}

	var posted message

	messages := "/channels/" + s.chat + "/messages"

	status := s.call(t, http.MethodPost, messages, map[string]string{"content": text}, &posted)
	if status != http.StatusOK {
		t.Fatalf("Discord answered %d to the command %q", status, text)
	}

	owner := liveAddress(s.owner)
	s.hears(messaging.MessageReceived{Message: messaging.Message{
		ID: posted.ID, Chat: liveAddress(s.chat), Sender: owner, User: owner, Group: true,
		Community: liveAddress(s.guild), Text: text, Time: time.Now(),
	}})
	s.work.Wait()

	var (
		answers []message
		all     strings.Builder
	)

	s.read(t, messages+"?limit=10&after="+posted.ID, &answers)

	for _, answer := range answers {
		all.WriteString(answer.Content + "\n")
	}

	s.read(t, messages+"/"+posted.ID, &posted)

	if len(posted.Reactions) != 1 || !posted.Reactions[0].Mine || posted.Reactions[0].Emoji.Name != done {
		t.Fatalf("%q got the reactions %+v and %q, want %s", text, posted.Reactions, all.String(), done)
	}

	return all.String()
}

func (s *liveServer) exists(t *testing.T, place string) bool {
	t.Helper()

	switch status := s.call(t, http.MethodGet, "/channels/"+place, nil, nil); status {
	case http.StatusOK:
		return true
	case http.StatusNotFound:
		return false
	default:
		t.Fatalf("Discord answered %d about channel %s", status, place)

		return false
	}
}

// sweep deletes the channels of this run, also those a failed run left.
func (s *liveServer) sweep(t *testing.T) {
	t.Helper()

	var channels []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	s.read(t, "/guilds/"+s.guild+"/channels", &channels)

	for _, channel := range channels {
		if !strings.HasSuffix(channel.Name, "-"+s.run) {
			continue
		}

		status := s.call(t, http.MethodDelete, "/channels/"+channel.ID, nil, nil)
		if status != http.StatusOK {
			t.Errorf("Discord answered %d to the deletion of #%s. Delete it by hand.", status, channel.Name)
		}
	}
}

// read gets what Discord has at path.
func (s *liveServer) read(t *testing.T, path string, into any) {
	t.Helper()

	status := s.call(t, http.MethodGet, path, nil, into)
	if status != http.StatusOK {
		t.Fatalf("Discord answered %d to GET %s", status, path)
	}
}

// call asks Discord without the bot's client. into may be nil.
func (s *liveServer) call(t *testing.T, method, path string, body, into any) int {
	t.Helper()

	var content io.Reader

	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}

		content = strings.NewReader(string(encoded))
	}

	// The cleanup also calls Discord, when the test's own context is over.
	ctx, stop := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
	defer stop()

	request, err := http.NewRequestWithContext(ctx, method, discordAPI+path, content)
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Authorization", "Bot "+s.token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "DiscordBot (https://github.com/totallynotdavid/botkit, live)")

	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		closeErr := answer.Body.Close()
		if closeErr != nil {
			t.Errorf("close the answer: %v", closeErr)
		}
	}()

	if into != nil && answer.StatusCode == http.StatusOK {
		err = json.NewDecoder(answer.Body).Decode(into)
		if err != nil {
			t.Fatal(err)
		}
	}

	return answer.StatusCode
}
