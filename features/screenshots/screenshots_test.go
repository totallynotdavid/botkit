package screenshots_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/screenshots"
	"github.com/risinghq/botkit/internal/chrome"
	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const takes = "use send_screenshot {} "

// served is a site with the pages of the tests, and a machine that no page may
// reach.
type served struct {
	site, private string
	port          uint16
	reached       atomic.Int32
}

func serve(t *testing.T) *served {
	t.Helper()

	_, err := chrome.New(openweb.Dialer(openweb.IsPublic))
	if errors.Is(err, chrome.ErrNotFound) {
		t.Skip("this machine has no Chrome")
	}

	here := &served{}

	private := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { here.reached.Add(1) }))
	t.Cleanup(private.Close)

	here.private = private.URL

	address, err := url.Parse(private.URL)
	if err != nil {
		t.Fatal(err)
	}

	here.port = netip.MustParseAddrPort(address.Host).Port()

	mux := http.NewServeMux()
	page := func(path, body string) {
		mux.HandleFunc("GET "+path, func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", "text/html")

			// The empty drawing tells the browser that the page has drawn itself.
			_, err := writer.Write([]byte("<!doctype html><title>Paint</title><style>body{margin:0}div{height:1000px}</style>" +
				`<canvas style="position:absolute"></canvas>` + body))
			if err != nil {
				t.Errorf("write a page: %v", err)
			}
		})
	}

	// The second half turns blue once someone scrolls to it.
	page("/long", `<div style="background:red;height:125vh"></div><div id="late"></div><script>
		alert("hello");
		new IntersectionObserver((seen) => { if (seen[0].isIntersecting) late.style.background = "blue"; }).observe(late);
	</script>`)
	page("/endless", strings.Repeat(`<div style="background:red"></div>`, 9))
	page("/nosy", `<div style="background:red"></div><iframe src="`+private.URL+`"></iframe><img src="`+private.URL+`/a.png">
		<script>fetch("`+private.URL+`", {mode: "no-cors"})</script>`)
	mux.Handle("GET /moved", http.RedirectHandler(private.URL, http.StatusFound))

	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)

	here.site = site.URL

	return here
}

func roomWith(t *testing.T, feature module.New) *botkittest.Room {
	t.Helper()

	return botkittest.NewServer(t, botkit.Bot{
		Name: "camera", Platforms: []messaging.Platform{discord.Platform()}, Modules: []module.New{botkittest.Puppet, feature},
	})
}

func pictureIn(t *testing.T, got botkittest.Answer) image.Image {
	t.Helper()

	for _, message := range got.Messages {
		if message.Image == nil {
			continue
		}

		picture, err := jpeg.Decode(bytes.NewReader(message.Image.Data))
		if err != nil {
			t.Fatalf("read the picture: %v", err)
		}

		return picture
	}

	t.Fatalf("there is no picture in %q", got.Text())

	return nil
}

func isNear(got, want color.Color) bool {
	const slack = 0x0800

	redGot, greenGot, blueGot, _ := got.RGBA()
	redWant, greenWant, blueWant, _ := want.RGBA()

	for _, pair := range [][2]uint32{{redGot, redWant}, {greenGot, greenWant}, {blueGot, blueWant}} {
		if max(pair[0], pair[1])-min(pair[0], pair[1]) > slack {
			return false
		}
	}

	return true
}

func TestAPictureShowsTheWholePage(t *testing.T) {
	t.Parallel()

	here := serve(t)
	room := roomWith(t, screenshots.Near(here.port))

	got := room.Write("ana", takes+here.site+"/long")
	if !strings.HasSuffix(got.Text(), "is: Paint") {
		t.Errorf("the tool said %q", got.Text())
	}

	picture := pictureIn(t, got)
	if size := picture.Bounds().Size(); size != image.Pt(1280, 2000) {
		t.Errorf("the picture is %v", size)
	}

	if top, bottom := picture.At(9, 9), picture.At(9, 1900); !isNear(top, color.RGBA{R: 255, A: 255}) || !isNear(bottom, color.RGBA{B: 255, A: 255}) {
		t.Errorf("the page is %v at its top and %v at its bottom", top, bottom)
	}

	phone := room.Write("ana", `use send_screenshot {"on": "phone"} `+here.site+"/endless")
	if size := pictureIn(t, phone).Bounds().Size(); size != image.Pt(780, 8000) {
		t.Errorf("the picture of a phone is %v", size)
	}

	if size := pictureIn(t, room.Write("ana", "!screenshot "+here.site+"/endless")).Bounds().Size(); size != image.Pt(1280, 4000) {
		t.Errorf("the picture of the command is %v", size)
	}
}

func TestAPageReachesNothingNearTheBot(t *testing.T) {
	t.Parallel()

	here := serve(t)
	room := roomWith(t, screenshots.Near(here.port))

	pictureIn(t, room.Write("ana", takes+here.site+"/nosy"))

	const refused = "error: That page could not be opened."

	for _, address := range []string{here.site + "/moved", here.private, strings.Replace(here.private, "http:", "https:", 1)} {
		if got := room.Write("ana", takes+address).Text(); got != refused {
			t.Errorf("%s: got %q", address, got)
		}
	}

	if got := roomWith(t, screenshots.New).Write("ana", takes+here.site+"/long").Text(); got != refused {
		t.Errorf("a page on the machine of the bot was shown: %q", got)
	}

	if times := here.reached.Load(); times != 0 {
		t.Errorf("pages reached the private machine %d times", times)
	}
}

func TestAScreenshotNeedsALink(t *testing.T) {
	t.Parallel()

	serve(t)

	if got := roomWith(t, screenshots.New).Write("ana", takes).Text(); !strings.HasPrefix(got, "error: There is no link") {
		t.Errorf("without a link, the tool said %q", got)
	}
}
