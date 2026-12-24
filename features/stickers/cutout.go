package stickers

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

const (
	// border is the white edge around a drawing, in pixels of a picture that is twice
	// as large as a sticker. It keeps dark lines visible in a dark chat.
	border = 14
	// solid is the least alpha of a pixel that gets an edge.
	solid = 128
)

var errEmptyDrawing = errors.New("the drawing is empty")

// cutOut trims a drawing to its shapes and puts a white edge around them, as if it
// was cut out of paper.
func cutOut(data []byte) ([]byte, error) {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read the drawing: %w", err)
	}

	drawn := image.NewNRGBA(decoded.Bounds())
	draw.Draw(drawn, drawn.Bounds(), decoded, decoded.Bounds().Min, draw.Src)

	shapes := boundsOf(drawn)
	if shapes.Empty() {
		return nil, errEmptyDrawing
	}

	paper := image.NewNRGBA(shapes.Inset(-border - 1))
	cutPaper(paper, drawn, shapes)
	draw.Draw(paper, shapes, drawn, shapes.Min, draw.Over)

	var cut bytes.Buffer

	err = png.Encode(&cut, paper)
	if err != nil {
		return nil, fmt.Errorf("write the drawing: %w", err)
	}

	return cut.Bytes(), nil
}

func boundsOf(drawn *image.NRGBA) image.Rectangle {
	var shapes image.Rectangle

	for y := drawn.Rect.Min.Y; y < drawn.Rect.Max.Y; y++ {
		for x := drawn.Rect.Min.X; x < drawn.Rect.Max.X; x++ {
			if isSolid(drawn, x, y) {
				shapes = shapes.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}

	return shapes
}

// cutPaper paints a white disc at each pixel where a shape ends, and white behind
// the others.
func cutPaper(paper, drawn *image.NRGBA, shapes image.Rectangle) {
	for row := shapes.Min.Y; row < shapes.Max.Y; row++ {
		for column := shapes.Min.X; column < shapes.Max.X; column++ {
			switch {
			case !isSolid(drawn, column, row):
			case isSolid(drawn, column-1, row) && isSolid(drawn, column+1, row) && isSolid(drawn, column, row-1) && isSolid(drawn, column, row+1):
				paper.Set(column, row, color.White)
			default:
				paintDisc(paper, column, row)
			}
		}
	}
}

func paintDisc(paper *image.NRGBA, centerX, centerY int) {
	for y := -border; y <= border; y++ {
		for x := -border; x <= border; x++ {
			if x*x+y*y <= border*border {
				paper.Set(centerX+x, centerY+y, color.White)
			}
		}
	}
}

func isSolid(drawn *image.NRGBA, x, y int) bool { return drawn.NRGBAAt(x, y).A >= solid }
