package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/web"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const reads = "use read_links {} "

func roomWith(t *testing.T, reader module.New) *botkittest.Room {
	t.Helper()

	return botkittest.NewServer(t, botkit.Bot{
		Name: "reader", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{botkittest.Puppet, reader},
	})
}

// newSite serves the pages of the tests.
func newSite(t *testing.T) string {
	t.Helper()

	mux := http.NewServeMux()
	page := func(path, kind, body string) {
		mux.HandleFunc("GET "+path, func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", kind)

			_, err := writer.Write([]byte(body))
			if err != nil {
				t.Errorf("write a page: %v", err)
			}
		})
	}

	page("/news", "text/html", `<html><head><title>News</title><meta name="description" content="Of today">
		<style>p { color: red }</style></head><body><header>Sign in</header><nav>Home</nav>
		<article><header><h1>Rain</h1></header><p>It <b>rained</b>
		a lot.</p><script>alert(1)</script></article><footer>Contact</footer></body></html>`)
	page("/main", "text/html", "<title>News</title><p>Try our app</p><main><p>It snowed.</p></main>")
	page("/old", "text/html; charset=iso-8859-1", "<p>ma\xf1ana</p>")
	page("/plain", "text/plain", "plain words")
	page("/long", "text/plain", strings.Repeat("a", web.MaxText+1))
	page("/empty", "text/html", `<div id="app"></div><script src="app.js"></script>`)
	page("/file", "application/pdf", "%PDF")
	mux.Handle("GET /moved", http.RedirectHandler("/plain", http.StatusFound))

	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)

	return site.URL
}

func TestALinkIsRead(t *testing.T) {
	t.Parallel()

	site := newSite(t)
	room := roomWith(t, func(context.Context, module.Host) (module.Module, error) {
		return web.Reading(func(netip.AddrPort) bool { return true }), nil
	})

	for path, want := range map[string]string{
		"/news":                   "News\nOf today\nRain\nIt rained a lot.",
		"/main":                   "/main\nNews\nIt snowed.",
		"/old":                    "mañana",
		"/plain).":                "plain words",
		"/moved":                  "plain words",
		"/long":                   "aaa\n(The page goes on.)",
		"/empty":                  "(The page has no text. It may need JavaScript.)",
		"/file":                   "(The link leads to a file, not to a page.)",
		"/none":                   "(The site answered: 404 Not Found.)",
		"/old " + site + "/plain": "mañana\n\n" + site + "/plain\nplain words",
	} {
		if got := room.Write("ana", reads+site+path).Text(); !strings.HasSuffix(got, want) {
			t.Errorf("%s: got %q, want %q at the end", path, got, want)
		}
	}

	quoted := botkittest.Message{From: "luis", Text: "Look: <" + site + "/plain>"}
	if got := room.Reply("ana", quoted, reads).Text(); !strings.HasSuffix(got, "/plain\nplain words") {
		t.Errorf("the link of the quoted message was read as %q", got)
	}

	if got := room.Write("ana", reads).Text(); !strings.HasPrefix(got, "error: There is no link") {
		t.Errorf("without a link, the tool said %q", got)
	}
}

func TestNothingNearTheBotIsRead(t *testing.T) {
	t.Parallel()

	if got := roomWith(t, web.New).Write("ana", reads+newSite(t)+"/plain").Text(); !strings.HasSuffix(got, web.Unreachable) {
		t.Errorf("a page on the machine of the bot was read: %q", got)
	}

	for address, public := range map[string]bool{
		"93.184.215.14:443":       true,
		"[2606:2800:21f::1]:80":   true,
		"93.184.215.14:22":        false,
		"127.0.0.1:80":            false,
		"[::1]:80":                false,
		"0.0.0.0:80":              false,
		"10.0.0.1:80":             false,
		"192.168.1.1:80":          false,
		"[::ffff:192.168.1.1]:80": false,
		"[64:ff9b::c0a8:101]:80":  false,
		"[2002:c0a8:101::1]:80":   false,
		"100.100.100.100:80":      false,
		"169.254.169.254:80":      false,
		"[fe80::1]:80":            false,
		"[fd7a:115c:a1e0::1]:443": false,
		"224.0.0.1:80":            false,
		"255.255.255.255:80":      false,
	} {
		if got := web.IsPublic(netip.MustParseAddrPort(address)); got != public {
			t.Errorf("isPublic(%s) = %t, want %t", address, got, public)
		}
	}
}
