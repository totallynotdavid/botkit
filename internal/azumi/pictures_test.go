package azumi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/internal/azumi"
	"github.com/risinghq/botkit/internal/chrome"
)

const (
	drawPage  = "render_html"
	shootPage = "screenshot_page"
)

func needChrome(t *testing.T) {
	t.Helper()

	_, err := chrome.New(&net.Dialer{})
	if errors.Is(err, chrome.ErrNotFound) {
		t.Skip("this machine has no Chrome")
	}
}

// drawing is what the model writes to draw html.
func drawing(t *testing.T, html string) string {
	t.Helper()

	input, err := json.Marshal(map[string]string{"html": html, "caption": "Look"})
	if err != nil {
		t.Fatal(err)
	}

	return string(input)
}

func sizeOf(t *testing.T, message botkittest.Message) image.Point {
	t.Helper()

	if message.Image == nil {
		t.Fatalf("the bot sent %+v, want a picture", message)
	}

	picture, err := jpeg.DecodeConfig(bytes.NewReader(message.Image.Data))
	if err != nil {
		t.Fatal(err)
	}

	return image.Pt(picture.Width, picture.Height)
}

func TestALayoutIsAsLargeAsWhatItShows(t *testing.T) {
	t.Parallel()
	needChrome(t)

	room, model := newGroup(t, unlimited())

	for html, want := range map[string]image.Point{
		`<div style="height:100px"></div>`: image.Pt(1440, 296),
		// A card made to fill the screen.
		`<style>body{padding:0;min-height:100vh}</style><div style="height:300px"></div>`: image.Pt(1440, 600),
		// A table that is wider than the page.
		`<style>body{padding:0}</style><div style="width:1000px;height:50px"></div>`: image.Pt(2000, 100),
		`<style>body{padding:0}</style><div style="height:9000px"></div>`:            image.Pt(1440, 8000),
	} {
		if got := sizeOf(t, posted(t, room, model, drawPage, drawing(t, html))); got != want {
			t.Errorf("%s is %v, want %v", html, got, want)
		}
	}
}

func TestALayoutHasNoNetwork(t *testing.T) {
	t.Parallel()
	needChrome(t)

	var visits atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { visits.Add(1) }))
	t.Cleanup(server.Close)

	room, model := openGroup(t, azumi.LocalBot(), unlimited())
	html := `<img src="` + server.URL + `/a.png"><script>fetch("` + server.URL + `/b")</script>`

	said := tell(room, model, ana, drawPage, drawing(t, html))
	expectPart(t, said, server.URL+"/a.png")
	expectPart(t, said, server.URL+"/b")

	if visits.Load() != 0 {
		t.Errorf("the page reached the network %d times", visits.Load())
	}
}

func TestAScreenshotShowsTheTopOrTheWholePage(t *testing.T) {
	t.Parallel()
	needChrome(t)

	page := serve(t, []byte(`<!doctype html><title>Paint</title><canvas style="height:3000px;display:block"></canvas>`))
	room, model := openGroup(t, azumi.LocalBot(), unlimited())

	top := sizeOf(t, posted(t, room, model, shootPage, `{"address": "`+page+`"}`))
	if top != image.Pt(2000, 2800) {
		t.Errorf("the top is %v", top)
	}

	whole := sizeOf(t, posted(t, room, model, shootPage, `{"address": "`+page+`", "whole": true}`))
	if whole.X != 1000 || whole.Y < 3000 {
		t.Errorf("the whole page is %v", whole)
	}
}

func TestAScreenshotIsOnlyOfTheWeb(t *testing.T) {
	t.Parallel()
	needChrome(t)

	room, model := newGroup(t, unlimited())

	for _, address := range []string{"file:///etc/hostname", "chrome://version", serve(t, []byte("private"))} {
		expectPart(t, tell(room, model, ana, shootPage, `{"address": "`+address+`"}`), "did not open")
	}
}
