package openweb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const (
	fileTimeout  = 20 * time.Second
	maxRedirects = 5
	megabyte     = 1 << 20

	pageType = "text/html"
	// maxNamed is how many files of a page are tried.
	maxNamed = 4
)

var errTooManyRedirects = errors.New("too many redirects")

// Files fetches a file by its address. An AI may choose the address here, unlike
// with Links, so a page it read could make it open one that carries what the chat
// said. Offer that only in a bot whose operator accepts it.
type Files struct{ http *http.Client }

// NewFiles opens the addresses that allowed accepts, such as IsPublic.
func NewFiles(allowed func(netip.AddrPort) bool) Files {
	return Files{http: &http.Client{
		Timeout: fileTimeout,
		Transport: &http.Transport{
			DialContext: Dialer(allowed).DialContext, DisableKeepAlives: true, ForceAttemptHTTP2: true,
		},
		CheckRedirect: func(_ *http.Request, past []*http.Request) error {
			if len(past) > maxRedirects {
				return errTooManyRedirects
			}

			return nil
		},
	}}
}

// File is what an address gave.
type File struct {
	Data []byte
	// Type is the MIME type. It is read from Data where it can be, because sites get
	// it wrong.
	Type string

	at *url.URL
}

// Get returns a file of up to most bytes. The address of a page stands for a file
// that the page names for its preview, of the first of kinds that it has. Get
// refuses anything else in words that tell an AI what to try next.
func (f Files) Get(ctx context.Context, address string, most int, kinds ...string) (File, error) {
	got, err := f.fetch(ctx, address, most)
	if err != nil || got.Type != pageType {
		return got, err
	}

	files := named(got.Data, got.at, kinds)
	for _, file := range files[:min(len(files), maxNamed)] {
		got, err = f.fetch(ctx, file, most)
		if ctx.Err() != nil {
			return File{}, err
		}

		kind, _, _ := strings.Cut(got.Type, "/")
		if err == nil && slices.Contains(kinds, kind) {
			return got, nil
		}
	}

	return File{}, messaging.Refuse("That is a page, and it names no file that can be used. Try another link.")
}

func (f Files) fetch(ctx context.Context, address string, most int) (File, error) {
	req, err := request(ctx, address)
	if err != nil {
		return File{}, err
	}

	response, err := f.http.Do(req)
	if err != nil {
		return File{}, unopened(ctx, err)
	}
	defer response.Body.Close() //nolint:errcheck // it is only read.

	if response.StatusCode != http.StatusOK {
		return File{}, messaging.Refuse("The site answered %s. Try another link.", response.Status)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, int64(most)+1))

	switch {
	case err != nil:
		return File{}, unopened(ctx, err)
	case len(data) == 0:
		return File{}, messaging.Refuse("The file is empty. Try another link.")
	case len(data) > most:
		return File{}, messaging.Refuse("The file has more than %d MB. Try a smaller one.", most/megabyte)
	default:
		return File{Data: data, Type: typeOf(data, response.Header.Get("Content-Type")), at: response.Request.URL}, nil
	}
}

func request(ctx context.Context, address string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil || req.URL.Host == "" || req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil, messaging.Refuse("%q is no address of a file. It starts with https://.", address)
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; botkit)")
	req.Header.Set("Accept", "image/*, video/*, audio/*, */*;q=0.5")

	return req, nil
}

// unopened says why a site gave nothing. The answer that asked for the file may
// itself have ended, which is no fault of the site.
func unopened(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("fetch a file: %w", ctx.Err())
	}

	failure, isOfNetwork := errors.AsType[net.Error](err)
	if isOfNetwork && failure.Timeout() {
		return messaging.Refuse("The site took too long. Try another link.")
	}

	switch {
	case errors.Is(err, errNotPublic):
		return messaging.Refuse("That address is not on the open web.")
	case errors.Is(err, errTooManyRedirects):
		return messaging.Refuse("The link leads from one address to the next without end. Try another link.")
	default:
		return messaging.Refuse("The site could not be reached. Try another link.")
	}
}

func typeOf(data []byte, declared string) string {
	const (
		unknown = "application/octet-stream"
		// An Ogg file is a recording far more often than a video.
		ogg = "application/ogg"
	)

	seen, _, _ := mime.ParseMediaType(http.DetectContentType(data)) //nolint:errcheck // it is always one.
	if seen == ogg {
		return "audio/ogg"
	}

	if seen != unknown && seen != "text/plain" {
		return seen
	}

	told, _, err := mime.ParseMediaType(declared)
	if err != nil {
		return seen
	}

	return told
}
