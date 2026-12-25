package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/risinghq/botkit/messaging"
)

// session is one run of asking Telegram for updates.
type session struct {
	api    *telegram.Bot
	me     *models.BotFullInfo
	http   *http.Client
	log    *slog.Logger
	names  *names
	groups *groups
	menu   menu

	// polling ends when stop is called.
	polling context.Context //nolint:containedctx // it is the life of the session, not of a call
	stop    context.CancelFunc

	// mu orders events, and guards the fields below.
	mu     sync.Mutex
	handle func(messaging.Event)
	closed bool
	up     bool
}

// open checks the token and publishes the commands. It receives nothing yet.
func (c *Client) open(ctx context.Context, handle func(messaging.Event)) (*session, error) {
	opened := &session{
		http: c.http, log: c.log, names: c.names, groups: c.groups, menu: newMenu(c.offered), handle: handle,
	}

	api, err := telegram.New(c.token,
		telegram.WithSkipGetMe(),
		telegram.WithServerURL(c.server),
		telegram.WithHTTPClient(pollTime, opened),
		telegram.WithNotAsyncHandlers(),
		telegram.WithAllowedUpdates(telegram.AllowedUpdates{
			models.AllowedUpdateMessage, models.AllowedUpdateEditedMessage,
			models.AllowedUpdateCallbackQuery,
		}),
		telegram.WithDefaultHandler(opened.onUpdate),
		telegram.WithErrorsHandler(opened.onError),
	)
	if err != nil {
		return nil, fmt.Errorf("set up Telegram: %w", err)
	}

	opened.api = api

	opened.me, err = api.GetMe(ctx)
	if err != nil {
		ended := sessionEnd(err)
		if ended != nil {
			return nil, ended
		}

		return nil, fmt.Errorf("sign in to Telegram: %w", err)
	}

	// The bot still answers typed commands without the menu.
	err = opened.menu.publish(ctx, api)
	if err != nil {
		c.log.Warn("could not publish the commands on Telegram", "error", err)
	}

	opened.polling, opened.stop = context.WithCancel(context.WithoutCancel(ctx))

	return opened, nil
}

// Do sends a request of the library. It learns from the requests for updates
// whether the bot is connected, which the library does not tell.
func (s *session) Do(request *http.Request) (*http.Response, error) {
	response, err := s.http.Do(request) //nolint:gosec // the library builds the address.
	if err != nil {
		err = withoutURL(err)
	}

	if strings.HasSuffix(request.URL.Path, "/getUpdates") && request.Context().Err() == nil {
		s.setUp(err == nil && response.StatusCode == http.StatusOK)
	}

	return response, err
}

// start reports the connection now, because Telegram holds the first request for
// updates until someone writes.
func (s *session) start() {
	s.setUp(true)

	go s.api.Start(s.polling)
}

// close drops every later event. It does not wait for the last request.
func (s *session) close() {
	s.stop()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.closed = true
}

func (s *session) emit(event messaging.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.closed {
		s.handle(event)
	}
}

func (s *session) setUp(connected bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed || s.up == connected {
		return
	}

	s.up = connected

	if connected {
		s.handle(messaging.Connected{})
	} else {
		s.handle(messaging.Disconnected{})
	}
}

func (s *session) isUp() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.up
}

// onError receives the errors of asking for updates. The library tries again
// after each, also after the ones that no retry fixes.
func (s *session) onError(err error) {
	if s.polling.Err() != nil {
		return
	}

	ended := sessionEnd(err)
	if ended == nil {
		s.log.Warn("Telegram", "error", err)

		return
	}

	s.stop()
	s.emit(messaging.SessionEnded{Reason: ended.Reason, Detail: ended.Detail, Remedy: ended.Remedy})
}

// sessionEnd returns why err ends the session, or nil when a retry can fix it.
func sessionEnd(err error) *messaging.SessionEndedError {
	switch {
	// Telegram answers "not found" to text that is no token at all.
	case errors.Is(err, telegram.ErrorUnauthorized), errors.Is(err, telegram.ErrorNotFound):
		return &messaging.SessionEndedError{
			Reason: messaging.LoggedOut,
			Detail: "Telegram refused the bot's token",
			Remedy: "copy the token from @BotFather into " + KeyToken + " and start the bot again",
		}
	case errors.Is(err, telegram.ErrorConflict) && strings.Contains(err.Error(), "webhook"):
		return &messaging.SessionEndedError{
			Reason: messaging.Replaced,
			Detail: "Telegram sends this bot's messages to a webhook",
			Remedy: "delete the bot's webhook, or use another bot's token",
		}
	case errors.Is(err, telegram.ErrorConflict):
		return &messaging.SessionEndedError{
			Reason: messaging.Replaced,
			Detail: "another program receives this bot's messages",
			Remedy: "stop the other program that uses this token, then start the bot again",
		}
	default:
		return nil
	}
}
