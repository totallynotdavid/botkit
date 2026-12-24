package web

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strings"

	"golang.org/x/net/html/charset"

	"github.com/risinghq/botkit/internal/openweb"
)

const (
	maxPage = 4 << 20

	unreachable = "(The page could not be opened.)"
)

type browser struct {
	http *http.Client
}

func newBrowser(allowed func(netip.AddrPort) bool) browser {
	return browser{http: &http.Client{Transport: &http.Transport{
		DialContext: openweb.Dialer(allowed).DialContext, DisableKeepAlives: true, ForceAttemptHTTP2: true,
	}}}
}

// open returns the text of a page, or in parentheses why there is none.
func (b browser) open(ctx context.Context, address string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return "(The link is not valid.)"
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; botkit)")
	req.Header.Set("Accept", "text/html, text/*;q=0.9, application/json;q=0.8")

	response, err := b.http.Do(req)
	if err != nil {
		return unreachable
	}
	defer response.Body.Close() //nolint:errcheck // it is only read.

	if response.StatusCode != http.StatusOK {
		return "(The site answered: " + response.Status + ".)"
	}

	return textIn(response)
}

func textIn(response *http.Response) string {
	header := response.Header.Get("Content-Type")

	kind, _, err := mime.ParseMediaType(header)
	if err != nil || !strings.HasPrefix(kind, "text/") && kind != "application/json" && kind != "application/xhtml+xml" {
		return "(The link leads to a file, not to a page.)"
	}

	body, err := charset.NewReader(io.LimitReader(response.Body, maxPage), header)
	if err != nil {
		return unreachable
	}

	if strings.Contains(kind, "html") {
		return textOf(body)
	}

	plain, err := io.ReadAll(body)
	if err != nil {
		return unreachable
	}

	return string(plain)
}
