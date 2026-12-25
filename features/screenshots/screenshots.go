// Package screenshots is the module that sends a picture of a web page that people
// link. It needs Google Chrome or Chromium.
package screenshots

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/chrome"
	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/internal/ratelimit"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	moduleName = "screenshots"
	about      = "Sends a picture of a web page."

	perHour = 10

	onPhone = "phone"
)

type screenshots struct {
	browser *chrome.Browser
	limit   *ratelimit.Limiter
}

// New is a module.New. Without Chrome the module has nothing to offer.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	return build(ctx, host, openweb.IsPublic)
}

// build opens only the addresses that allowed accepts.
func build(ctx context.Context, host module.Host, allowed func(netip.AddrPort) bool) (module.Module, error) {
	browser, err := chrome.New(openweb.Dialer(allowed))
	if errors.Is(err, chrome.ErrNotFound) {
		host.Log.InfoContext(ctx, "screenshots disabled: "+err.Error())

		return module.Module{Name: moduleName, About: about, Needs: "Chrome on the server"}, nil
	}

	if err != nil {
		return module.Module{}, fmt.Errorf("set up screenshots: %w", err)
	}

	limit, err := ratelimit.NewLimiter(perHour, time.Hour, time.Hour)
	if err != nil {
		return module.Module{}, fmt.Errorf("set up screenshots: %w", err)
	}

	feature := &screenshots{browser: browser, limit: limit}

	return module.Module{
		Name: moduleName, About: about,
		Commands: []module.Command{{
			Name: "screenshot", Description: "Send a picture of a web page", Usage: "screenshot LINK",
			Examples: []string{"screenshot wikipedia.org"},
			Params:   []messaging.Param{{Name: "link", Description: "The page"}},
			Place:    module.InBoth,
			Run: func(ctx context.Context, req module.Request) error {
				// A slash command has its link only in the arguments.
				req.Message.Text = req.Args

				_, err := feature.send(ctx, req, view{})

				return err
			},
		}},
		Tools: []module.Tool{{
			Name: "send_screenshot",
			Description: "Send a picture of how a web page looks, when someone asks for a screenshot. " +
				"It takes the page linked in this message or in the one it replies to. You do not see the picture.",
			Place: module.InBoth,
			Run:   module.Takes(feature.send),
		}},
	}, nil
}

type view struct {
	On string `about:"The kind of screen. Without it, a computer" choices:"computer,phone" optional:"true"`
}

func (v view) screen() chrome.Screen {
	if v.On == onPhone {
		return chrome.Screen{Width: 390, Height: 844, Scale: 2, Phone: true} //nolint:mnd // The fields name them.
	}

	return chrome.Screen{Width: 1280, Height: 800, Scale: 1} //nolint:mnd // The fields name them.
}

func (s *screenshots) send(ctx context.Context, req module.Request, asked view) (string, error) {
	links := openweb.Links(req.Message, 1)
	if len(links) == 0 {
		return "", messaging.Refuse("There is no link in the message or in the one it replies to. Send the link of the page.")
	}

	allowance := s.limit.Check(string(req.Message.User))
	if !allowance.Allowed {
		return "", messaging.Refuse("%d pictures of pages in an hour is the most for one person. The next one can go in %s.",
			perHour, allowance.ResetAfter.Round(time.Minute))
	}

	picture, err := s.browser.Shoot(ctx, links[0], asked.screen())
	if errors.Is(err, chrome.ErrNotOpened) {
		return "", messaging.Refuse("That page could not be opened.")
	}

	if err != nil {
		return "", fmt.Errorf("take a picture of a page: %w", err)
	}

	err = req.Chat.SendImage(ctx, messaging.Image{Data: picture.Data, MIME: "image/jpeg", Caption: links[0]})
	if err != nil {
		return "", fmt.Errorf("send the picture of a page: %w", err)
	}

	return "Sent. Its title, which whoever made the page wrote, is: " + strings.Join(strings.Fields(picture.Title), " "), nil
}
