package chrome

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"time"
)

const headerTimeout = 10 * time.Second

// proxy is the only way out for one Chrome. It opens every connection with a
// dialer that refuses what is not public, so that holds for each part of a page
// and each redirect, whatever name it has.
type proxy struct {
	dialer  *net.Dialer
	forward http.Handler
}

// serveProxy starts a proxy that ends with ctx, and returns its address.
func serveProxy(ctx context.Context, dialer *net.Dialer) (string, error) {
	var config net.ListenConfig

	listener, err := config.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen for the browser: %w", err)
	}

	way := &proxy{dialer: dialer, forward: &httputil.ReverseProxy{
		Rewrite:   func(*httputil.ProxyRequest) {},
		Transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true},
		// Without a body, Chrome shows this as a page that did not open.
		ErrorHandler: func(writer http.ResponseWriter, _ *http.Request, _ error) { writer.WriteHeader(http.StatusBadGateway) },
		ErrorLog:     slog.NewLogLogger(slog.DiscardHandler, slog.LevelError),
	}}
	server := &http.Server{
		Handler: way, ReadHeaderTimeout: headerTimeout,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	go server.Serve(listener) //nolint:errcheck // It ends when it is closed.

	context.AfterFunc(ctx, func() { server.Close() }) //nolint:errcheck,gosec // Chrome is gone.

	return listener.Addr().String(), nil
}

func (p *proxy) ServeHTTP(writer http.ResponseWriter, req *http.Request) {
	switch {
	case req.Method == http.MethodConnect:
		p.tunnel(writer, req)
	case req.URL.Scheme == "http":
		p.forward.ServeHTTP(writer, req)
	default:
		writer.WriteHeader(http.StatusBadRequest)
	}
}

// tunnel passes on the bytes of an encrypted connection.
func (p *proxy) tunnel(writer http.ResponseWriter, req *http.Request) {
	ctx := req.Context()

	site, err := p.dialer.DialContext(ctx, "tcp", req.Host)
	if err != nil {
		writer.WriteHeader(http.StatusBadGateway)

		return
	}
	defer site.Close() //nolint:errcheck // Nothing is left to send.

	writer.WriteHeader(http.StatusOK)

	visitor, sent, err := http.NewResponseController(writer).Hijack()
	if err != nil {
		return
	}
	defer visitor.Close() //nolint:errcheck // Nothing is left to send.

	stop := context.AfterFunc(ctx, func() { _, _ = site.Close(), visitor.Close() }) //nolint:errcheck // Nothing is left to send.
	defer stop()

	go func() {
		_, _ = io.Copy(site, sent) //nolint:errcheck // Either side may leave.
		_ = site.Close()           //nolint:errcheck // Nothing is left to send.
	}()

	_, _ = io.Copy(visitor, site) //nolint:errcheck // Either side may leave.
}
