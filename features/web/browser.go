package web

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"

	"golang.org/x/net/html/charset"
)

const (
	maxPage = 4 << 20

	unreachable = "(The page could not be opened.)"
)

var errNotPublic = errors.New("the address is not public")

type browser struct {
	http *http.Client
}

func newBrowser(allowed func(netip.AddrPort) bool) browser {
	// Control sees the address after the name is resolved, for each redirect too, so
	// no name can lead to a machine near the bot.
	dialer := net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		target, err := netip.ParseAddrPort(address)
		if err != nil || !allowed(target) {
			return errNotPublic
		}

		return nil
	}}

	// No proxy, because the proxy would open the connection instead.
	return browser{http: &http.Client{Transport: &http.Transport{
		DialContext: dialer.DialContext, DisableKeepAlives: true, ForceAttemptHTTP2: true,
	}}}
}

// isPublic refuses the machines that only the host of the bot can reach: its own
// services, its network, a VPN, and the metadata service of a cloud.
func isPublic(target netip.AddrPort) bool {
	const web, secureWeb = 80, 443

	address := target.Addr().Unmap()
	if target.Port() != web && target.Port() != secureWeb || !address.IsGlobalUnicast() || address.IsPrivate() {
		return false
	}

	for _, reserved := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
		// These IPv6 addresses hold an IPv4 address, which can be a private one.
		"64:ff9b::/32", "2001::/32", "2002::/16",
	} {
		if netip.MustParsePrefix(reserved).Contains(address) {
			return false
		}
	}

	return true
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
