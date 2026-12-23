package web_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/features/web"
)

// newWeb serves Wikipedia, Serper, two feeds of the time now and the pages they
// lead to.
func newWeb(t *testing.T, now time.Time) string {
	t.Helper()

	mux := http.NewServeMux()
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)

	serve := func(pattern, kind string, body func(req *http.Request) string) {
		mux.HandleFunc(pattern, func(writer http.ResponseWriter, req *http.Request) {
			writer.Header().Set("Content-Type", kind)

			_, err := io.WriteString(writer, strings.ReplaceAll(body(req), "SITE", site.URL))
			if err != nil {
				t.Errorf("write a page: %v", err)
			}
		})
	}

	serve("GET /wikipedia/{language}", "application/json", func(req *http.Request) string {
		if req.PathValue("language") != "es" || !strings.Contains(req.FormValue("gsrsearch"), "lima") {
			return `{"batchcomplete": true}`
		}

		return `{"query": {"pages": [{"title": "Lima", "extract": "Capital del Perú.", "fullurl": "SITE/lima"}]}}`
	})
	serve("POST /serper", "application/json", func(req *http.Request) string {
		if req.Header.Get("X-Api-Key") != "k" {
			t.Errorf("Serper got the key %q", req.Header.Get("X-Api-Key"))
		}

		return `{"organic": [{"title": "Ceviche", "snippet": "The best ceviche.", "link": "SITE/gone"}]}`
	})
	serve("GET /lima", "text/html", func(*http.Request) string {
		return "<p>" + strings.Repeat("Nada. ", 1000) + "</p><p>Lima tiene diez millones de habitantes.</p>"
	})

	date := func(age time.Duration) string { return now.Add(-age).Format(time.RFC1123Z) }

	serve("GET /rss", "application/rss+xml", func(*http.Request) string {
		return fmt.Sprintf(`<rss><channel>
			<item><title>El dólar sube</title><description>&lt;p&gt;Cotización de ayer.&lt;/p&gt;</description>
				<link>SITE/gone/1</link><pubDate>%s</pubDate></item>
			<item><title>El dólar baja</title><description>Cotización de hoy.</description>
				<link>SITE/gone/2</link><pubDate>%s</pubDate></item>
			<item><title>Dólar antiguo</title><link>SITE/gone/3</link><pubDate>%s</pubDate></item>
			</channel></rss>`, date(24*time.Hour), date(time.Hour), date(web.KeptFor+time.Hour))
	})
	serve("GET /atom", "application/atom+xml", func(*http.Request) string {
		return `<feed><entry><title>Go 1.26 is released</title><summary>Faster.</summary>
			<link rel="alternate" href="SITE/gone/4"/><published>2026-02-10T00:00:00Z</published></entry></feed>`
	})

	return site.URL
}

func search(room *botkittest.Room, words string) string {
	return room.Write("ana", `use search_web {"words": "`+words+`", "language": "es", "answer": "en"}`).Text()
}

func TestASearchReadsTheBestPages(t *testing.T) {
	t.Parallel()

	site := newWeb(t, time.Now())
	got := search(roomWith(t, web.Near(site)), "habitantes Lima")

	for _, want := range []string{"\n\nLima\n" + site + "/lima\n", "Lima tiene diez millones de habitantes."} {
		if !strings.Contains(got, want) {
			t.Errorf("the search has no %q: %q", want, got)
		}
	}
}

func TestASearchFindsTheNewsOfTheFeeds(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC)
	site := newWeb(t, start)
	room := roomWith(t, web.Near(site), botkittest.StartingAt(start),
		botkittest.Setting("SEARCH_FEEDS", site+"/rss,"+site+"/broken, "+site+"/atom"))

	room.Advance(web.RefreshEvery)
	room.Advance(web.RefreshEvery)

	got := search(room, "DOLAR cotizacion")
	want := "\n\nEl dólar baja\n" + site + "/gone/2\nPublished 2026-03-02 11:00 UTC\nCotización de hoy." +
		"\n\nEl dólar sube\n" + site + "/gone/1\nPublished 2026-03-01 12:00 UTC\nCotización de ayer.\n\nWrite your answer in the language en."

	if !strings.HasSuffix(got, want) || strings.Contains(got, web.Unsure) {
		t.Errorf("got %q, want %q at the end", got, want)
	}

	if got := search(room, "go 1.26"); !strings.HasSuffix(got, "Published 2026-02-10 00:00 UTC\nFaster.\n\nWrite your answer in the language en.") {
		t.Errorf("the Atom feed gave %q", got)
	}

	if got := search(room, `dolar \" OR`); !strings.Contains(got, web.Unsure) {
		t.Errorf("pages without all the words gave %q", got)
	}

	room.SkipAhead(web.KeptFor)
	room.Advance(web.RefreshEvery)

	if got := search(room, "dolar cotizacion"); !strings.HasPrefix(got, "error: This search found nothing") {
		t.Errorf("old news gave %q", got)
	}
}

func TestSerperIsAskedOnlyWhenTheRestHasTooLittle(t *testing.T) {
	t.Parallel()

	site := newWeb(t, time.Now())
	room := roomWith(t, web.Near(site), botkittest.Setting("SERPER_API_KEY", "k"))

	if got := search(room, "ceviche"); !strings.HasSuffix(got, "\n\nCeviche\n"+site+"/gone\nThe best ceviche.\n\nWrite your answer in the language en.") {
		t.Errorf("without other pages, the search gave %q", got)
	}

	if got := search(room, "lima capital"); strings.Contains(got, "Ceviche") {
		t.Errorf("Serper was asked too: %q", got)
	}

	if got := search(roomWith(t, web.Near(site)), "ceviche"); !strings.HasPrefix(got, "error: This search found nothing") {
		t.Errorf("without a key, the search gave %q", got)
	}
}
