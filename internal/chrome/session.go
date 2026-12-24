package chrome

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

var errEnded = errors.New("the browser ended")

type (
	fields = map[string]any

	// message is an answer to a command, or an event of a page.
	message struct {
		ID     int             `json:"id"`
		Method string          `json:"method"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
)

// session speaks the DevTools protocol with one Chrome, a command at a time.
type session struct {
	commands io.Writer
	heard    <-chan message
	// page is the session ID of the only tab.
	page   string
	last   int
	loaded bool
}

func newSession(ctx context.Context, talk pipes) *session {
	heard := make(chan message)

	go func() {
		defer close(heard)

		reader := bufio.NewReader(talk.answers)

		for {
			line, err := reader.ReadBytes(0)
			if err != nil {
				return
			}

			var got message
			if json.Unmarshal(line[:len(line)-1], &got) != nil {
				return
			}

			select {
			case heard <- got:
			case <-ctx.Done():
				return
			}
		}
	}()

	return &session{commands: talk.commands, heard: heard}
}

func (s *session) shoot(ctx context.Context, address string, screen Screen) (Picture, error) {
	err := s.open(ctx, screen)
	if err != nil {
		return Picture{}, err
	}

	err = s.visit(ctx, address)
	if err != nil {
		return Picture{}, err
	}

	seen := s.settle(ctx)
	screen.Height = min(max(seen.Height, screen.Height), maxHeight)

	err = s.grow(ctx, screen)
	if err != nil {
		return Picture{}, err
	}

	var shot struct {
		Data []byte `json:"data"`
	}

	err = s.call(ctx, "Page.captureScreenshot", fields{"format": "jpeg", "quality": quality}, &shot)

	return Picture{Data: shot.Data, Title: seen.Title}, err
}

// grow makes the screen as high as the picture. Chrome could also take a picture
// beyond the screen, but it then waits up to half a minute on some pages.
func (s *session) grow(ctx context.Context, screen Screen) error {
	s.evaluate(ctx, noteHeights, nil)

	err := s.resize(ctx, screen)
	if err != nil {
		return err
	}

	s.evaluate(ctx, keepHeights, nil)

	return nil
}

func (s *session) resize(ctx context.Context, screen Screen) error {
	return s.call(ctx, "Emulation.setDeviceMetricsOverride", fields{
		"width": screen.Width, "height": screen.Height, "deviceScaleFactor": screen.Scale, "mobile": screen.Phone,
	}, nil)
}

// open makes the tab.
func (s *session) open(ctx context.Context, screen Screen) error {
	var made struct {
		Target  string `json:"targetId"`
		Session string `json:"sessionId"`
	}

	err := s.call(ctx, "Browser.setDownloadBehavior", fields{"behavior": "deny"}, nil)
	if err != nil {
		return err
	}

	var version struct {
		UserAgent string `json:"userAgent"`
	}

	err = s.call(ctx, "Browser.getVersion", fields{}, &version)
	if err != nil {
		return err
	}

	err = s.call(ctx, "Target.createTarget", fields{"url": "about:blank"}, &made)
	if err != nil {
		return err
	}

	err = s.call(ctx, "Target.attachToTarget", fields{"targetId": made.Target, "flatten": true}, &made)
	if err != nil {
		return err
	}

	s.page = made.Session

	for _, step := range []struct {
		method string
		params fields
	}{
		{"Page.enable", fields{}},
		// Some sites refuse a program that does not say what it is.
		{"Emulation.setUserAgentOverride", fields{"userAgent": version.UserAgent + " botkit/1.0 (+https://github.com/risinghq/botkit)"}},
	} {
		err := s.call(ctx, step.method, step.params, nil)
		if err != nil {
			return err
		}
	}

	return s.resize(ctx, screen)
}

// visit returns once the page has loaded, or took too long to.
func (s *session) visit(ctx context.Context, address string) error {
	waiting, cancel := context.WithTimeout(ctx, loading)
	defer cancel()

	var gone struct {
		Error string `json:"errorText"`
	}

	s.loaded = false

	err := s.call(waiting, "Page.navigate", fields{"url": address}, &gone)
	if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w in time", ErrNotOpened)
	}

	if err != nil {
		return err
	}

	if gone.Error != "" {
		return fmt.Errorf("%w: %s", ErrNotOpened, gone.Error)
	}

	for !s.loaded {
		_, err := s.next(waiting)
		if errors.Is(err, errEnded) {
			return err
		}

		if err != nil {
			break
		}
	}

	return nil
}

type look struct {
	Title  string `json:"title"`
	Height int    `json:"height"`
}

// settle returns nothing for a page that is still busy. Its picture is then as
// high as the screen.
func (s *session) settle(ctx context.Context) look {
	var seen look

	s.evaluate(ctx, fmt.Sprintf(settle, maxHeight), &seen)

	return seen
}

// evaluate runs script in the page and reads what it returns into result, which
// stays as it is when the page is too busy to run it.
func (s *session) evaluate(ctx context.Context, script string, result any) {
	waiting, cancel := context.WithTimeout(ctx, settling)
	defer cancel()

	var got struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}

	err := s.call(waiting, "Runtime.evaluate", fields{
		"expression": script, "awaitPromise": true, "returnByValue": true,
	}, &got)
	if err != nil || result == nil {
		return
	}

	_ = json.Unmarshal(got.Result.Value, result) //nolint:errcheck // The page can return anything.
}

// call sends a command and reads its answer into result.
func (s *session) call(ctx context.Context, method string, params fields, result any) error {
	sent, err := s.send(method, params)
	if err != nil {
		return err
	}

	for {
		got, err := s.next(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}

		switch {
		case got.ID != sent:
		case got.Error != nil:
			return fmt.Errorf("%s: %s", method, got.Error.Message) //nolint:err113 // Chrome wrote it.
		case result == nil:
			return nil
		default:
			err := json.Unmarshal(got.Result, result)
			if err != nil {
				return fmt.Errorf("read the answer of %s: %w", method, err)
			}

			return nil
		}
	}
}

func (s *session) send(method string, params fields) (int, error) {
	s.last++

	command := fields{"id": s.last, "method": method, "params": params}
	if s.page != "" {
		command["sessionId"] = s.page
	}

	line, err := json.Marshal(command)
	if err != nil {
		return 0, fmt.Errorf("write %s: %w", method, err)
	}

	_, err = s.commands.Write(append(line, 0))
	if err != nil {
		return 0, fmt.Errorf("write %s: %w", method, err)
	}

	return s.last, nil
}

// next returns the next message, and sees to the events among them.
func (s *session) next(ctx context.Context) (message, error) {
	select {
	case got, open := <-s.heard:
		if !open {
			return got, errEnded
		}

		switch got.Method {
		case "Page.loadEventFired":
			s.loaded = true
		case "Page.javascriptDialogOpening":
			// A page waits for the answer to its dialog.
			_, err := s.send("Page.handleJavaScriptDialog", fields{"accept": false})

			return got, err
		}

		return got, nil
	case <-ctx.Done():
		return message{}, fmt.Errorf("wait for the browser: %w", ctx.Err())
	case <-time.After(timeout):
		return message{}, errEnded
	}
}
