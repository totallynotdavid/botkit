package site

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/risinghq/botkit/module"
)

const (
	// keepFront is how old the front page may be. Anyone can ask for it, so it must
	// not cost a look at the database each time.
	keepFront = 5 * time.Minute

	frontCache  = "public, max-age=300"
	frontPolicy = "default-src 'none'; style-src 'unsafe-inline'; font-src 'self'; img-src 'self' data:; " +
		"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"
)

// front serves the page that anyone sees.
type front struct {
	module.Front

	log *slog.Logger

	mu      sync.Mutex
	page    []byte
	written time.Time
}

func (f *front) serve(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", f.show)

	if f.Files != nil {
		mux.Handle("GET /front/", http.StripPrefix("/front/", f.files()))
	}
}

func (f *front) show(writer http.ResponseWriter, request *http.Request) {
	// Others get this page too, so it is written even when this visitor leaves.
	page := f.current(context.WithoutCancel(request.Context()))
	if page == nil {
		http.Error(writer, "The page does not work now. Try again later.", http.StatusInternalServerError)

		return
	}

	header := writer.Header()
	header.Set("Content-Security-Policy", frontPolicy)
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", frontCache)

	http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(page))
}

// current is the page, written again when it is old. When that fails, the old one
// stays.
func (f *front) current(ctx context.Context) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.page != nil && time.Since(f.written) < keepFront {
		return f.page
	}

	page, err := f.Write(ctx)
	if err != nil {
		f.log.ErrorContext(ctx, "front page not written", "error", err)

		return f.page
	}

	f.page, f.written = page, time.Now()

	return page
}

func (f *front) files() http.Handler {
	server := http.FileServerFS(f.Files)

	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "public, max-age=86400")
		server.ServeHTTP(writer, request)
	})
}
