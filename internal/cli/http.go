package cli

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	// maxRequestBody is the most bytes of a request a hook reads.
	maxRequestBody = 64 << 10

	readTimeout = 10 * time.Second
	// hookTimeout bounds one request, which may wait for a messaging service.
	hookTimeout = 30 * time.Second
	// stopTimeout is how long the requests in progress have to finish when the
	// bot stops.
	stopTimeout = 5 * time.Second
)

// Hook is an HTTP request a bot answers while it runs, so another program can
// make it act. The bot's Command sets HTTP, and every request carries the
// operator's token. The offline REPL answers none.
type Hook struct {
	// Pattern is an http.ServeMux pattern with a method, such as "POST /tasks".
	Pattern string
	// Handle answers one request. A *messaging.RefusalError is sent to the client as
	// the reason; any other error is logged and the client learns only that it
	// failed.
	Handle func(request *http.Request, transport messaging.Transport) (Response, error)
}

// Response is the answer to a request: a status and a body sent as JSON.
type Response struct {
	Status int
	Body   any
}

type failure struct {
	Error string `json:"error"`
}

// HookHandler answers requests that carry token with hooks.
func HookHandler(hooks []Hook, token string, transport messaging.Transport, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	for _, hook := range hooks {
		mux.HandleFunc(hook.Pattern, func(writer http.ResponseWriter, request *http.Request) {
			ctx, cancel := context.WithTimeout(request.Context(), hookTimeout)
			defer cancel()

			request = request.WithContext(ctx)
			request.Body = http.MaxBytesReader(writer, request.Body, maxRequestBody)

			response, err := hook.Handle(request, transport)
			if err != nil {
				response = failed(ctx, hook, err, log)
			}

			respond(ctx, writer, response, log)
		})
	}

	return authorized(token, mux, log)
}

// authorized passes on the requests that carry token. It compares digests, so
// the time it takes tells nothing about the token, its length included.
func authorized(token string, next http.Handler, log *slog.Logger) http.Handler {
	want := sha256.Sum256([]byte(token))

	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		scheme, given, _ := strings.Cut(request.Header.Get("Authorization"), " ")
		got := sha256.Sum256([]byte(given))

		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			writer.Header().Set("WWW-Authenticate", "Bearer")
			respond(request.Context(), writer, Response{
				Status: http.StatusUnauthorized, Body: failure{Error: "The bearer token is missing or wrong."},
			}, log)

			return
		}

		next.ServeHTTP(writer, request)
	})
}

// failed logs an error that is not the client's, and returns what to answer.
func failed(ctx context.Context, hook Hook, err error, log *slog.Logger) Response {
	refusal, refused := errors.AsType[*messaging.RefusalError](err)
	if refused {
		return Response{Status: http.StatusUnprocessableEntity, Body: failure{Error: refusal.Text}}
	}

	log.ErrorContext(ctx, "request failed", "request", hook.Pattern, "error", err)

	return Response{Status: http.StatusBadGateway, Body: failure{Error: "The bot could not do that. Its log has the reason."}}
}

func respond(ctx context.Context, writer http.ResponseWriter, response Response, log *slog.Logger) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(response.Status)

	err := json.NewEncoder(writer).Encode(response.Body)
	if err != nil {
		log.WarnContext(ctx, "answer not delivered", "error", err)
	}
}

// startHooks listens for requests at cfg. It returns once the port is open, and
// stop waits for the requests in progress. Without an address it does nothing.
func startHooks(ctx context.Context, client messaging.Transport, hooks []Hook, cfg config.HTTP, log *slog.Logger) (stop func(), err error) {
	if cfg.Addr == "" {
		return func() {}, nil
	}

	var listen net.ListenConfig

	listener, err := listen.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("listen at %s: %w", config.KeyHTTPAddr, err)
	}

	log.InfoContext(ctx, "listening for requests", "address", listener.Addr().String())

	// Requests outlive ctx, so the ones in progress when the bot stops can finish.
	requests, cancel := context.WithCancel(context.WithoutCancel(ctx))

	var running sync.WaitGroup

	handler := HookHandler(hooks, cfg.Token, client, log)
	server := &http.Server{
		Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			running.Add(1)
			defer running.Done()

			handler.ServeHTTP(writer, request)
		}),
		ReadTimeout: readTimeout,
		ErrorLog:    slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		BaseContext: func(net.Listener) context.Context { return requests },
	}

	running.Go(func() {
		served := server.Serve(listener)
		if !errors.Is(served, http.ErrServerClosed) {
			log.ErrorContext(requests, "stopped listening for requests", "error", served)
		}
	})

	return func() {
		defer cancel()

		grace, done := context.WithTimeout(requests, stopTimeout)
		defer done()

		late := server.Shutdown(grace)
		if late != nil {
			cancel()
			log.WarnContext(requests, "requests cut off while stopping", "error", errors.Join(late, server.Close()))
		}

		running.Wait()
	}, nil
}
