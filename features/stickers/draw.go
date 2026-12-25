package stickers

import (
	"context"
	_ "embed" // embeds the page that holds a drawing.
	"errors"
	"fmt"

	"github.com/risinghq/botkit/internal/typst"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const maxDrawingBytes = 40_000

// drawingPage is twice as large as a sticker at the resolution of typst, which opens
// no address that a drawing names.
//
//go:embed drawing.typ
var drawingPage string

type drawing struct {
	SVG      string `about:"One svg element with xmlns=\"http://www.w3.org/2000/svg\" and viewBox=\"0 0 512 512\"" json:"svg"`
	Say      string `about:"Words that the sticker speaks, only when someone asks for a sticker that talks"        json:"say"      optional:"true"`
	Language string `about:"The language of those words, as two letters such as es"                                json:"language" optional:"true"`
}

func (s *stickers) drawTool() module.Tool {
	return module.Tool{
		Name: "draw_sticker",
		Description: "Draw a new sticker as an SVG, when someone asks for a sticker of something and there is no picture of it. " +
			"Draw one subject that fills the canvas and leaves 20 units free at each side, on a transparent background: no backdrop, frame or shadow. It gets a white edge like a sticker of paper. " +
			"Build it from a few large, smooth shapes, with curved paths rather than bare circles and boxes. " +
			"Use flat, bright colours, an outline of 10 to 14 units in one dark colour with round joins, a lighter and a darker tone for depth, and a face with a clear feeling. " +
			"Draw what is behind first. Write words only when someone asks for them, large, with font-family=\"Noto Sans, DejaVu Sans\" and font-weight=\"900\". " +
			"Use no scripts, no links and no images. The chat sees the sticker, so do not describe it.",
		Place: module.InBoth,
		Run:   module.Takes(s.draw),
	}
}

func (s *stickers) draw(ctx context.Context, req module.Request, asked drawing) (string, error) {
	picture, err := s.render(ctx, asked.SVG)
	if err != nil {
		return "", err
	}

	made, err := s.maker.Draw(ctx, picture, "image/png")
	if err != nil {
		return "", err
	}

	if asked.Say != "" {
		made.Sound, err = s.maker.Speak(ctx, asked.Say, asked.Language, maxSpokenRunes)
		if err != nil {
			return "", err
		}
	}

	return sentAs(made), send(ctx, req, made)
}

func (s *stickers) render(ctx context.Context, svg string) ([]byte, error) {
	if len(svg) > maxDrawingBytes {
		return nil, messaging.Refuse("The drawing is too long. Use fewer and simpler shapes.")
	}

	picture, err := s.drawer.Render(ctx, drawingPage, map[string]string{"drawing.svg": svg})
	if broken, ok := errors.AsType[*typst.RenderError](err); ok {
		return nil, messaging.Refuse("The drawing does not work: %s", broken.Stderr)
	}

	if errors.Is(err, typst.ErrLimit) || errors.Is(err, typst.ErrTooLarge) {
		return nil, messaging.Refuse("The drawing is too complex. Use fewer and simpler shapes.")
	}

	if err != nil {
		return nil, fmt.Errorf("draw a sticker: %w", err)
	}

	cut, err := cutOut(picture)
	if errors.Is(err, errEmptyDrawing) {
		return nil, messaging.Refuse("The drawing shows nothing.")
	}

	return cut, err
}
