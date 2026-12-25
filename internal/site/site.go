// Package site is the website of a bot: its operator signs in, switches the
// modules off and on, and sees and changes what they keep. The browser side is in
// the directory web, whose build in dist is a part of the binary.
package site

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// maxForm is the most bytes of a filled form.
	maxForm = 64 << 10
	// timeout bounds one request, which may ask a messaging service for names.
	timeout = 30 * time.Second
)

//go:embed all:dist
var built embed.FS

// Bot is what the website is about.
type Bot struct {
	Name string
	// Password lets the operator in.
	Password string
	Switches *module.Switches
	Pages    []module.Page
	Glances  []module.Glance
	Carrier  *module.Carrier
	// Front is the page that anyone sees, or nil.
	Front *module.Front
	Visit func() module.Visit
}

type site struct {
	bot      Bot
	sessions *sessions
	log      *slog.Logger
}

// New serves the website. What the browser reads and writes is under /site/, the
// public page of a bot that has one is at /, and any other path is the app.
func New(bot Bot, log *slog.Logger) http.Handler {
	served := &site{bot: bot, sessions: newSessions(bot.Password), log: log}
	mux := http.NewServeMux()

	mux.HandleFunc("POST /site/session", served.signIn)
	mux.HandleFunc("DELETE /site/session", served.signOut)

	for pattern, answer := range map[string]answer{
		"GET /site/bot":                                    served.describe,
		"GET /site/overview":                               served.overview,
		"GET /site/cargo":                                  served.cargo,
		"GET /site/cargo/{chat}":                           served.cargoOf,
		"POST /site/cargo/{chat}":                          served.carry,
		"PUT /site/features/{feature}":                     served.turn,
		"GET /site/pages/{feature}":                        served.page,
		"POST /site/pages/{feature}/{section}/{action...}": served.act,
	} {
		mux.Handle(pattern, served.signedIn(served.json(answer)))
	}

	mux.Handle("GET /site/pictures/{feature}/{section}", served.signedIn(http.HandlerFunc(served.picture)))
	mux.HandleFunc("/site/", http.NotFound)
	mux.Handle("/", app())

	if bot.Front != nil {
		public := &front{Front: *bot.Front, log: log}
		public.serve(mux)
	}

	return guarded(policy(), http.NewCrossOriginProtection().Handler(mux))
}

// inline finds the scripts in a page. The one there is sets light or dark before
// the first paint.
var inline = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// policy lets the page load only what is the website's own.
func policy() string {
	page, err := built.ReadFile("dist/index.html")
	if err != nil {
		panic(err) // the build has it.
	}

	found := inline.FindAllSubmatch(page, -1)
	scripts := append(make([]string, 0, len(found)+1), "'self'")

	for _, script := range found {
		digest := sha256.Sum256(script[1])
		scripts = append(scripts, "'sha256-"+base64.StdEncoding.EncodeToString(digest[:])+"'")
	}

	return "default-src 'self'; img-src 'self' data:; font-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src " +
		strings.Join(scripts, " ") + "; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
}

// guarded keeps other sites from framing the website, and bounds each request.
func guarded(policy string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		header := writer.Header()
		header.Set("Content-Security-Policy", policy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")

		ctx, cancel := context.WithTimeout(request.Context(), timeout)
		defer cancel()

		request.Body = http.MaxBytesReader(writer, request.Body, maxForm)
		next.ServeHTTP(writer, request.WithContext(ctx))
	})
}

// app serves the built files. A path that is no file is a page of the app.
func app() http.Handler {
	files, err := fs.Sub(built, "dist")
	if err != nil {
		panic(err) // dist is a constant.
	}

	server := http.FileServerFS(files)

	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/assets/") {
			// Their names change with what is in them.
			writer.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			writer.Header().Set("Cache-Control", "no-cache")

			if path.Ext(request.URL.Path) == "" {
				request.URL.Path = "/"
			}
		}

		server.ServeHTTP(writer, request)
	})
}

// answer handles a request, and returns what to send as JSON.
type answer func(request *http.Request) (any, error)

type failure struct {
	Error string `json:"error"`
}

var errNotFound = errors.New("there is no such page")

func (s *site) json(handle answer) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := handle(request)
		if err != nil {
			s.fail(writer, request, err)

			return
		}

		s.send(writer, request, http.StatusOK, body)
	})
}

// fail tells the operator what a module refused. The reason of another error is
// only in the log, because it can hold what the bot keeps private.
func (s *site) fail(writer http.ResponseWriter, request *http.Request, err error) {
	refusal, refused := errors.AsType[*messaging.RefusalError](err)

	switch {
	case refused:
		s.send(writer, request, http.StatusUnprocessableEntity, failure{Error: refusal.Text})
	case errors.Is(err, errNotFound), errors.Is(err, module.ErrNoFeature):
		s.send(writer, request, http.StatusNotFound, failure{Error: "This page does not exist."})
	default:
		s.log.ErrorContext(request.Context(), "website request failed", "path", request.URL.Path, "error", err)
		s.send(writer, request, http.StatusInternalServerError,
			failure{Error: "The bot could not do that. Its log has the reason."})
	}
}

func (s *site) send(writer http.ResponseWriter, request *http.Request, status int, body any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)

	err := json.NewEncoder(writer).Encode(body)
	if err != nil {
		s.log.WarnContext(request.Context(), "website answer not delivered", "error", err)
	}
}

// read decodes the body of a request.
func read[T any](request *http.Request) (T, error) { //nolint:ireturn // T is a struct at every call.
	var body T

	raw, err := io.ReadAll(request.Body)
	if err == nil {
		err = json.Unmarshal(raw, &body)
	}

	if err != nil {
		return body, messaging.Refuse("The request could not be read.")
	}

	return body, nil
}
