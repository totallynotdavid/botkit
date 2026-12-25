package cli

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/risinghq/botkit/internal/config"
	"github.com/risinghq/botkit/internal/site"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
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

type failure struct {
	Error string `json:"error"`
}

// noticePage shows a module.Notice. It loads nothing.
const noticePage = `<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
:root { color-scheme: light dark; }
body { margin: 0; min-height: 100dvh; display: grid; place-content: center; padding: 2rem;
	box-sizing: border-box; font: 1.05rem/1.5 system-ui, sans-serif; text-align: center; }
h1 { margin: 0 0 .5rem; font-size: 1.4rem; }
p { margin: 0; max-width: 28rem; opacity: .75; }
</style></head>
<body><main><h1>{{.Title}}</h1><p>{{.Text}}</p></main></body></html>
`

// HookHandler answers the public hooks, and the others for requests that carry
// token.
func HookHandler(hooks []module.Hook, token string, transport messaging.Transport, log *slog.Logger) http.Handler {
	public, private := http.NewServeMux(), http.NewServeMux()

	for _, hook := range hooks {
		mux := private
		if hook.Public {
			mux = public
		}

		mux.Handle(hook.Pattern, answering(hook, transport, log))
	}

	guarded := authorized(token, private, log)

	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, pattern := public.Handler(request)
		if pattern == "" {
			guarded.ServeHTTP(writer, request)

			return
		}

		public.ServeHTTP(writer, request)
	})
}

func answering(hook module.Hook, transport messaging.Transport, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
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

// authorized passes on the requests that carry token, and none when it is empty.
// It compares digests, so the time it takes tells nothing about the token, its
// length included.
func authorized(token string, next http.Handler, log *slog.Logger) http.Handler {
	want := sha256.Sum256([]byte(token))

	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		scheme, given, _ := strings.Cut(request.Header.Get("Authorization"), " ")
		got := sha256.Sum256([]byte(given))

		if token == "" || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			writer.Header().Set("WWW-Authenticate", "Bearer")
			respond(request.Context(), writer, module.Response{
				Status: http.StatusUnauthorized, Body: failure{Error: "The bearer token is missing or wrong."},
			}, log)

			return
		}

		next.ServeHTTP(writer, request)
	})
}

// failed logs an error that is not the client's, and returns what to answer.
func failed(ctx context.Context, hook module.Hook, err error, log *slog.Logger) module.Response {
	refusal, refused := errors.AsType[*messaging.RefusalError](err)
	if refused {
		return module.Response{Status: http.StatusUnprocessableEntity, Body: failure{Error: refusal.Text}}
	}

	log.ErrorContext(ctx, "request failed", "request", hook.Pattern, "error", err)

	return module.Response{Status: http.StatusBadGateway, Body: failure{Error: "The bot could not do that. Its log has the reason."}}
}

func respond(ctx context.Context, writer http.ResponseWriter, response module.Response, log *slog.Logger) {
	header := writer.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")

	var err error

	if response.Notice == nil {
		header.Set("Content-Type", "application/json")
		writer.WriteHeader(response.Status)

		err = json.NewEncoder(writer).Encode(response.Body)
	} else {
		err = show(writer, response.Status, response.Notice)
	}

	if err != nil {
		log.WarnContext(ctx, "answer not delivered", "error", err)
	}
}

// show answers a browser with notice.
func show(writer http.ResponseWriter, status int, notice *module.Notice) error {
	page, err := template.New("notice").Parse(noticePage)
	if err != nil {
		return fmt.Errorf("read the page of a notice: %w", err)
	}

	header := writer.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	// The address can hold a code of the service that sent the person here.
	header.Set("Referrer-Policy", "no-referrer")
	writer.WriteHeader(status)

	err = page.Execute(writer, notice)
	if err != nil {
		return fmt.Errorf("write the page of a notice: %w", err)
	}

	return nil
}

// requestHandler answers for the hooks, and for the website if the bot has one.
func requestHandler(client messaging.Transport, built module.Built, cfg settings, log *slog.Logger) http.Handler {
	hooks := HookHandler(built.Hooks, cfg.http.Token, client, log)
	if !cfg.site {
		return hooks
	}

	mux := http.NewServeMux()
	for _, hook := range built.Hooks {
		mux.Handle(hook.Pattern, hooks)
	}

	mux.Handle("/", site.New(site.Bot{
		Name: cfg.name, Password: cfg.http.Password, Switches: built.Switches, Pages: built.Pages, Glances: built.Glances,
		Carrier: built.Carrier, Front: built.Front, Visit: func() module.Visit { return built.Visit(client, time.Now()) },
	}, log))

	return mux
}

// listen answers requests at cfg with handler. It returns once the port is open,
// and stop waits for the requests in progress. Without an address it does nothing.
func listen(ctx context.Context, cfg config.HTTP, handler http.Handler, log *slog.Logger) (stop func(), err error) {
	if cfg.Addr == "" {
		return func() {}, nil
	}

	var open net.ListenConfig

	listener, err := open.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("listen at %s: %w", config.KeyHTTPAddr, err)
	}

	log.InfoContext(ctx, "listening for requests", "address", listener.Addr().String())

	// Requests outlive ctx, so the ones in progress when the bot stops can finish.
	requests, cancel := context.WithCancel(context.WithoutCancel(ctx))

	var running sync.WaitGroup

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
