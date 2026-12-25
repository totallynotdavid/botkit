// Package chrome takes pictures of web pages with Google Chrome or Chromium.
package chrome

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const (
	// maxHeight is how much of a long page a picture shows, in pixels.
	maxHeight = 4000
	// minCut is how high a picture stays that ends below an element.
	minCut = 200
	// maxWidth is how far a page of Draw widens for a table.
	maxWidth   = 1200
	maxRefused = 10
	quality    = 85

	timeout = 40 * time.Second
	// loading and settling are how long a page may take before the picture is taken
	// anyway.
	loading  = 12 * time.Second
	settling = 8 * time.Second
	// waitDelay is how long the pipes may stay open once Chrome was killed.
	waitDelay = 2 * time.Second
)

var (
	// ErrNotOpened is returned for a page that Chrome cannot show.
	ErrNotOpened = errors.New("the page did not open")
	// ErrNotFound is returned when the machine has no Chrome.
	ErrNotFound = errors.New("chrome not found on PATH")

	errOffline = errors.New("this page has no network")
)

// Browser opens each page in a new Chrome, which knows no logins and forgets all.
type Browser struct {
	path   string
	dialer *net.Dialer
	// turn has room for one, because a page can take much of the machine.
	turn chan struct{}
}

// Screen is the size of a window. A narrow one gets the page for phones.
type Screen struct {
	Width, Height int
	// Scale is how many pixels of the picture make one of the page.
	Scale float64
	Phone bool
	// TopOnly leaves out what someone would scroll to.
	TopOnly bool
	// CutAfter is a CSS selector. The picture ends just below the first element that it
	// finds, whatever TopOnly says. It changes nothing when it finds none.
	CutAfter string
	// Languages are those that the page is asked for in, as in an Accept-Language
	// header.
	Languages string
}

// Picture is a JPEG of a page.
type Picture struct {
	Data  []byte
	Title string
	// Width and Height are those of the page that it shows.
	Width, Height int
	// Refused are the addresses that a page of Draw asked for, up to maxRefused.
	Refused []string
}

// New finds Chrome on the PATH. It opens every connection with dialer.
func New(dialer *net.Dialer) (*Browser, error) {
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "chrome"} {
		path, err := exec.LookPath(name)
		if err == nil {
			return &Browser{path: path, dialer: dialer, turn: make(chan struct{}, 1)}, nil
		}
	}

	return nil, ErrNotFound
}

// Shoot takes a picture of the page at address, from its top to maxHeight. Chrome
// also opens files of this machine, so only an address of the web is let through.
func (b *Browser) Shoot(ctx context.Context, address string, screen Screen) (Picture, error) {
	page, err := url.Parse(address)
	if err != nil || page.Scheme != "http" && page.Scheme != "https" {
		return Picture{}, fmt.Errorf("%w: it is not on the web", ErrNotOpened)
	}

	return b.use(ctx, b.dialer, func(ctx context.Context, tab *session) (Picture, error) {
		return tab.shoot(ctx, address, screen)
	})
}

// Draw takes a picture of a page that is given as HTML, as large as what it shows.
// The page is width wide, or more when a table needs it. It reaches no network.
func (b *Browser) Draw(ctx context.Context, html string, width int) (Picture, error) {
	offline := &net.Dialer{Control: func(string, string, syscall.RawConn) error { return errOffline }}

	return b.use(ctx, offline, func(ctx context.Context, tab *session) (Picture, error) {
		return tab.draw(ctx, html, width)
	})
}

// use runs work in a new Chrome that opens every connection with dialer.
func (b *Browser) use(
	ctx context.Context, dialer *net.Dialer, work func(context.Context, *session) (Picture, error),
) (Picture, error) {
	select {
	case b.turn <- struct{}{}:
	case <-ctx.Done():
		return Picture{}, fmt.Errorf("wait for the browser: %w", ctx.Err())
	}

	defer func() { <-b.turn }()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	home, err := os.MkdirTemp("", "botkit-chrome-")
	if err != nil {
		return Picture{}, fmt.Errorf("make a profile: %w", err)
	}
	defer os.RemoveAll(home) //nolint:errcheck // It is a temporary directory.

	tab, stop, err := b.start(ctx, home, dialer)
	if err != nil {
		return Picture{}, err
	}
	// It must end before its profile is removed.
	defer stop()

	return work(ctx, tab)
}

// start runs a Chrome that takes commands through two pipes, so no port is open.
func (b *Browser) start(ctx context.Context, home string, dialer *net.Dialer) (*session, func(), error) {
	ctx, cancel := context.WithCancel(ctx)

	way, err := serveProxy(ctx, dialer)
	if err != nil {
		cancel()

		return nil, nil, err
	}

	// #nosec G204 -- New finds the program, and the page is not an argument.
	cmd := exec.CommandContext(ctx, b.path,
		"--headless", "--remote-debugging-pipe", "--user-data-dir="+filepath.Join(home, "profile"),
		// The bypass list makes it use the proxy for this machine too.
		"--proxy-server=http://"+way, "--proxy-bypass-list=<-loopback>",
		"--disable-quic", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--no-first-run", "--disable-extensions", "--disable-background-networking", "--disable-component-update",
		"--disable-sync", "--mute-audio", "--hide-scrollbars", "about:blank")
	// It gets none of the settings of the bot, which hold its secrets.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + home, "LANG=en_US.UTF-8"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = waitDelay

	talk, err := openPipes(cmd)
	if err != nil {
		cancel()

		return nil, nil, err
	}

	err = cmd.Start()

	talk.started()

	if err != nil {
		cancel()
		talk.close()

		return nil, nil, fmt.Errorf("start the browser: %w", err)
	}

	stop := func() {
		cancel()

		_ = cmd.Wait() //nolint:errcheck // It was killed.

		talk.close()
	}

	return newSession(ctx, talk), stop, nil
}

// pipes are the ends that the bot holds, and those that Chrome has as its files 3
// and 4.
type pipes struct {
	commands, answers *os.File
	theirs            []*os.File
}

func openPipes(cmd *exec.Cmd) (pipes, error) {
	read, commands, err := os.Pipe()
	if err != nil {
		return pipes{}, fmt.Errorf("open a pipe: %w", err)
	}

	answers, write, err := os.Pipe()
	if err != nil {
		_, _ = read.Close(), commands.Close() //nolint:errcheck // Nothing was written.

		return pipes{}, fmt.Errorf("open a pipe: %w", err)
	}

	cmd.ExtraFiles = []*os.File{read, write}

	return pipes{commands: commands, answers: answers, theirs: cmd.ExtraFiles}, nil
}

// started lets go of the ends of Chrome, so that reading ends when Chrome does.
func (p pipes) started() {
	for _, file := range p.theirs {
		_ = file.Close() //nolint:errcheck // The bot writes nothing to it.
	}
}

func (p pipes) close() {
	_, _ = p.commands.Close(), p.answers.Close() //nolint:errcheck // Chrome is gone.
}
