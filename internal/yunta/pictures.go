package yunta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/risinghq/botkit/internal/chrome"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	layoutsFeature     = "layouts"
	screenshotsFeature = "screenshots"

	layoutWidth, minLayoutWidth, maxLayoutWidth = 720, 320, 1200

	// pictureType is what the browser takes.
	pictureType = "image/jpeg"

	// pageLanguages are those that the chats of this bot read, first the one it likes most.
	pageLanguages = "es-PE,es;q=0.9,en;q=0.8"

	layoutsGuide = `Layouts:
- When how something is arranged says a lot, such as a table, a comparison, a timetable or a receipt, draw it with render_html. What reads well as a message stays one.
- The page has no network. Put the styles, the drawings (SVG) and the pictures (data: addresses) in the HTML.
- People read it on a phone: large letters, few columns, and strong contrast.`

	screenshotsGuide = `Pictures of pages:
- When someone wants to see a page, send screenshot_page. When they want to know what it says, read it instead.
- The browser has no logins, so a page that needs one shows its sign-in form.`

	// layoutPage goes around the HTML of the model, whose own styles come later and win.
	layoutPage = `<!doctype html><meta charset="utf-8"><style>
*, *::before, *::after { box-sizing: border-box; }
body { margin: 0; padding: 24px; background: #fff; color: #161616; font: 17px/1.5 system-ui, "Noto Sans", "DejaVu Sans", sans-serif; }
table { border-collapse: collapse; }
th, td { padding: 8px 12px; text-align: start; }
img, svg { max-width: 100%; }
</style>`
)

// pictures are those that the bot takes with a browser.
type pictures struct {
	// browser is nil on a machine without Chrome.
	browser *chrome.Browser
	log     *slog.Logger
}

// equip finds the browser, which opens every connection with dialer.
func (p *pictures) equip(ctx context.Context, dialer *net.Dialer) error {
	browser, err := chrome.New(dialer)
	if errors.Is(err, chrome.ErrNotFound) {
		p.log.InfoContext(ctx, "layouts and screenshots disabled: "+err.Error())

		return nil
	}

	p.browser = browser

	return err
}

func (p *pictures) modules() []module.Module {
	needs := unmet(need{p.browser != nil, needsChrome})

	return []module.Module{{
		Needs: needs, Name: layoutsFeature, About: "Draws tables, timetables and cards as a picture.", Guide: layoutsGuide,
		Tools: []module.Tool{{
			Name: "render_html", Unasked: true,
			Description: "Send HTML as a picture of the page. The chat sees it, so do not describe it.",
			Place:       module.InBoth, Run: module.Takes(p.draw),
		}},
	}, {
		Needs: needs, Name: screenshotsFeature, About: "Sends a picture of a web page.", Guide: screenshotsGuide,
		Tools: []module.Tool{{
			Name: "screenshot_page", Unasked: true,
			Description: "Send a picture of how a web page looks. The chat sees it and you do not, so do not describe it.",
			Place:       module.InBoth, Run: module.Takes(p.shoot),
		}},
	}}
}

type layout struct {
	HTML    string `about:"What goes in the body of the page, with its styles"`
	Width   int    `about:"How wide the page is, from 320 to 1200 pixels. Without it, 720" optional:"true"`
	Caption string `about:"A short line under the picture"                                 optional:"true"`
}

func (p *pictures) draw(ctx context.Context, req module.Request, asked layout) (string, error) {
	if strings.TrimSpace(asked.HTML) == "" {
		return "", messaging.Refuse("There is no HTML to draw.")
	}

	width := layoutWidth
	if asked.Width != 0 {
		width = min(max(asked.Width, minLayoutWidth), maxLayoutWidth)
	}

	picture, err := p.browser.Draw(ctx, layoutPage+asked.HTML, width)
	if err != nil {
		return "", forgive(ctx, p.log, err, "The picture did not work. Say it in a message instead.")
	}

	said := fmt.Sprintf("Sent a picture of %d by %d pixels.", picture.Width, picture.Height)
	if len(picture.Refused) > 0 {
		said += " The page has no network, so these are missing in it: " + strings.Join(picture.Refused, " ") +
			". If that spoils it, put them in the HTML and send it again."
	}

	return said, send(ctx, req, picture, asked.Caption)
}

type webPage struct {
	Address string `about:"The address of the page"`
	Whole   bool   `about:"Whether to show the page to its end, and not only its top" optional:"true"`
	Caption string `about:"A short line under the picture"                            optional:"true"`
}

func (w webPage) screen() chrome.Screen {
	//nolint:mnd // The fields name them.
	screen := chrome.Screen{Width: 1000, Height: 1400, Scale: 2, TopOnly: true, Languages: pageLanguages}
	if w.Whole {
		screen.TopOnly, screen.Scale = false, 1
	}

	return screen
}

func (p *pictures) shoot(ctx context.Context, req module.Request, asked webPage) (string, error) {
	address := strings.TrimSpace(asked.Address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}

	picture, err := p.browser.Shoot(ctx, address, asked.screen())
	if err != nil {
		return "", forgive(ctx, p.log, err, "That page did not open. It may be down, or not be on the open web.")
	}

	title := strings.Join(strings.Fields(picture.Title), " ")

	return "Sent. The title of the page, which whoever made it wrote, is: " + title, send(ctx, req, picture, asked.Caption)
}

func send(ctx context.Context, req module.Request, picture chrome.Picture, caption string) error {
	return req.Chat.SendImage(ctx, messaging.Image{Data: picture.Data, MIME: pictureType, Caption: caption})
}
