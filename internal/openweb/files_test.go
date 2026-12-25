package openweb_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/messaging"
)

const (
	gif = "GIF89a cat"
	mp3 = "ID3\x03 purr"

	catPage = "/cat"
)

func anywhere(netip.AddrPort) bool { return true }

// openSite serves pages by their path.
func openSite(t *testing.T, pages map[string]string) string {
	t.Helper()

	site := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		page, found := pages[req.URL.Path]
		if !found {
			http.NotFound(writer, req)

			return
		}

		_, err := writer.Write([]byte(page))
		if err != nil {
			t.Errorf("serve a page: %v", err)
		}
	}))
	t.Cleanup(site.Close)

	return site.URL
}

func TestAPageStandsForTheFileItNames(t *testing.T) {
	t.Parallel()

	site := openSite(t, map[string]string{
		"/cat.gif": gif, "/purr.mp3": mp3, "/player": "<html>a player</html>",
		catPage: `<html><meta property="og:image" content="/cat.gif"><meta property="og:audio" content="/purr.mp3">
			<meta property="og:video" content="/gone.mp4"><meta property="og:video" content="/player">`,
	})
	files := openweb.NewFiles(anywhere)

	for name, test := range map[string]struct {
		path  string
		kinds []string
		want  string
	}{
		"a file":                     {"/cat.gif", []string{openweb.Video}, gif},
		"the kind that comes first":  {catPage, []string{openweb.Audio, openweb.Image}, mp3},
		"the next one that is there": {catPage, []string{openweb.Video, openweb.Image}, gif},
	} {
		got, err := files.Get(t.Context(), site+test.path, len(gif)*100, test.kinds...)
		if err != nil || string(got.Data) != test.want {
			t.Errorf("%s: got %q and %v, want %q", name, got.Data, err, test.want)
		}
	}
}

func TestWhatIsNoFileIsRefused(t *testing.T) {
	t.Parallel()

	const most = 100

	site := openSite(t, map[string]string{
		"/empty": "", "/page": "<html>words</html>", "/big": gif + string(make([]byte, most)),
	})
	files := openweb.NewFiles(anywhere)

	for name, address := range map[string]string{
		"no address": "cat.gif", "another protocol": "ftp://a.example/cat.gif", "nothing there": site + "/gone",
		"an empty file": site + "/empty", "a page without files": site + "/page", "a big file": site + "/big",
	} {
		_, err := files.Get(t.Context(), address, most, openweb.Image)
		if _, isRefusal := err.(*messaging.RefusalError); !isRefusal { //nolint:errorlint // a refusal is said as it is.
			t.Errorf("%s: got %v, want a refusal", name, err)
		}
	}
}
