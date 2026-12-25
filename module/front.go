package module

import (
	"context"
	"io/fs"
)

// Front is the page that anyone sees at the address of the website. The bot
// designs it as a whole: the dashboard of the operator is behind the sign-in, and
// has a look of its own.
type Front struct {
	// Write returns the page as HTML. The website keeps it for some minutes, and lets
	// it neither run a script nor load from elsewhere.
	Write func(ctx context.Context) ([]byte, error)
	// Files are what the page loads, such as a font. They are at /front/.
	Files fs.FS
}

func (a *assembly) addFront(built *Module) {
	if built.Front == nil {
		return
	}

	if a.front != nil {
		panic("module: two modules have a front page")
	}

	a.front = built.Front
}
