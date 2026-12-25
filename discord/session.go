package discord

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo"
	disgobot "github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/cache"
	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/voice"
	"github.com/gorilla/websocket"
	dave "github.com/thomas-vilte/dave-go/session"

	"github.com/risinghq/botkit/messaging"
)

const (
	handshakeTimeout = 45 * time.Second
	closeTimeout     = 5 * time.Second
)

// session is one Connect: disgo's client and the handler its events go to.
type session struct {
	client *disgobot.Client
	// offered are the slash commands.
	offered []messaging.CommandSpec
	// needed are the permissions the bot's duties take.
	needed []rule

	// mu orders the events and guards the fields below.
	mu     sync.Mutex
	handle func(messaging.Event)
	// closed stops the events. disgo may still be reconnecting when the session
	// closes.
	closed bool
	// ready is set between a Connected event and the next Disconnected.
	ready bool
}

// open connects to Discord. It returns once the bot is authenticated.
func (c *Client) open(ctx context.Context, handle func(messaging.Event)) (*session, error) {
	started := &session{handle: handle, offered: c.offered, needed: permissionsFor(c.duties)}
	log := slog.New(withoutDebug{next: c.log.Handler()})

	options := append([]disgobot.ConfigOpt{
		disgobot.WithLogger(log),
		disgobot.WithGatewayConfigOpts(
			gateway.WithIntents(
				gateway.IntentGuilds,
				gateway.IntentGuildMembers,
				gateway.IntentGuildMessages,
				gateway.IntentGuildVoiceStates,
				gateway.IntentDirectMessages,
				gateway.IntentMessageContent,
			),
			gateway.WithDialer(started.dialer()),
		),
		disgobot.WithGatewayCloseHandler(started.onClose),
		// Members are read from the API when a permission depends on them, so a
		// role taken away a moment ago counts.
		disgobot.WithCacheConfigOpts(cache.WithCaches(
			cache.FlagGuilds, cache.FlagRoles, cache.FlagChannels, cache.FlagVoiceStates,
		)),
		// Discord lets nobody into a call without its end-to-end encryption.
		disgobot.WithVoiceManagerConfigOpts(
			voice.WithDaveSessionCreateFunc(dave.CreateFunc()),
			voice.WithDaveSessionLogger(log),
		),
		disgobot.WithEventListenerFunc(func(*events.Ready) { started.onReady() }),
		disgobot.WithEventListenerFunc(func(*events.Resumed) { started.onReady() }),
		disgobot.WithEventListenerFunc(started.onMessage),
		disgobot.WithEventListenerFunc(started.onEdit),
		disgobot.WithEventListenerFunc(started.onJoin),
		// Discord sends GuildReady for each server it has the bot in, and GuildJoin
		// when somebody adds it to one. The check asks Discord for the bot's roles,
		// and the gateway must not wait for it.
		//nolint:contextcheck // ctx bounds the connecting, and servers arrive long after it.
		disgobot.WithEventListenerFunc(func(event *events.GuildReady) {
			go started.checkPermissions(guild{CacheGuild: event.Guild, client: event.Client()}, c.log)
		}),
		//nolint:contextcheck // as above.
		disgobot.WithEventListenerFunc(func(event *events.GuildJoin) {
			go started.checkPermissions(guild{CacheGuild: event.Guild, client: event.Client()}, c.log)
		}),
		//nolint:contextcheck // ctx bounds the connecting, and commands arrive long after it.
		disgobot.WithEventListenerFunc(func(event *events.ApplicationCommandInteractionCreate) {
			// The answer to Discord is a request, and the gateway must not wait for it.
			go c.onCommand(started, event)
		}),
		//nolint:contextcheck // as above.
		disgobot.WithEventListenerFunc(func(event *events.ComponentInteractionCreate) {
			go c.onPress(started, event)
		}),
	}, c.options...)

	client, err := disgo.New(c.token, options...)
	if err != nil {
		if isMalformedToken(err) {
			return nil, &messaging.SessionEndedError{Reason: messaging.LoggedOut, Detail: "malformed token", Remedy: tokenRemedy}
		}

		return nil, fmt.Errorf("set up the discord client: %w", err)
	}

	started.client = client

	err = client.OpenGateway(ctx)
	if err != nil {
		started.close() //nolint:contextcheck // ctx may be why the dial failed, and closing needs time.

		end := sessionEnd(err)
		if end != nil {
			return nil, &messaging.SessionEndedError{Reason: end.Reason, Detail: end.Detail, Remedy: end.Remedy}
		}

		return nil, fmt.Errorf("connect to discord: %w", err)
	}

	c.log.Info("add the bot to a server with this link",
		slog.String("link", addLink(client.ApplicationID, 0, started.needed)))
	c.publish(ctx, client)

	return started, nil
}

func (s *session) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()

	s.client.Close(ctx)
}

// emit gives event to the handler, one at a time, until the session closes.
func (s *session) emit(event messaging.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.closed {
		s.handle(event)
	}
}

func (s *session) onReady() {
	s.mu.Lock()
	s.ready = true
	s.mu.Unlock()

	s.emit(messaging.Connected{})
}

func (s *session) isReady() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.ready
}

// onDrop runs each time a gateway socket closes.
func (s *session) onDrop() {
	s.mu.Lock()
	dropped := s.ready
	s.ready = false
	s.mu.Unlock()

	if dropped {
		s.emit(messaging.Disconnected{})
	}
}

// onClose runs when disgo gives up on the connection.
func (s *session) onClose(_ gateway.Gateway, err error) {
	if errors.Is(err, net.ErrClosed) {
		return
	}

	end := sessionEnd(err)
	if end == nil {
		end = &messaging.SessionEnded{Reason: messaging.Refused, Detail: err.Error(), Remedy: "check the log, then start the bot again"}
	}

	s.emit(*end)
}

// dialer returns gorilla's default dialer with sockets that report when they
// close. disgo reconnects on its own without telling anyone, and this is the
// only place that sees every drop.
func (s *session) dialer() *websocket.Dialer {
	return &websocket.Dialer{
		Proxy:            http.ProxyFromEnvironment,
		HandshakeTimeout: handshakeTimeout,
		NetDialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			var dialer net.Dialer

			socket, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, fmt.Errorf("dial the gateway: %w", err)
			}

			return &watchedConn{Conn: socket, closed: sync.OnceFunc(s.onDrop)}, nil
		},
	}
}

type watchedConn struct {
	net.Conn

	closed func()
}

func (c *watchedConn) Close() error {
	defer c.closed()

	return c.Conn.Close() //nolint:wrapcheck // the wrapper must look like the socket it wraps.
}

const (
	tokenRemedy = "copy a new token from the bot's page in Discord's developer portal into " + KeyToken

	intentsRemedy = "turn on the Server Members and Message Content intents on the bot's page in Discord's developer portal"
)

// sessionEnd reads the close code that tells a bot not to come back. It returns
// nil for any other error.
func sessionEnd(err error) *messaging.SessionEnded {
	closed, ok := errors.AsType[*websocket.CloseError](err)
	if !ok {
		return nil
	}

	code := gateway.CloseEventCodeByCode(closed.Code)
	if code.Reconnect {
		return nil
	}

	end := &messaging.SessionEnded{Reason: messaging.Refused, Detail: fmt.Sprintf("%d %s", closed.Code, closed.Text)}

	switch code {
	case gateway.CloseEventCodeAuthenticationFailed:
		end.Reason, end.Remedy = messaging.LoggedOut, tokenRemedy
	case gateway.CloseEventCodeDisallowedIntent, gateway.CloseEventCodeInvalidIntent:
		end.Remedy = intentsRemedy
	case gateway.CloseEventCodeInvalidAPIVersion:
		end.Reason, end.Remedy = messaging.Outdated, "update botkit"
	default:
		end.Remedy = "look the code up in Discord's gateway documentation"
	}

	return end
}

// isMalformedToken reports whether disgo could not read the application's ID
// out of the token. Its error has no type or value to compare with.
func isMalformedToken(err error) bool {
	return errors.Is(err, api.ErrNoBotToken) || strings.Contains(err.Error(), "application id from")
}
