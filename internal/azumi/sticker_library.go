package azumi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/media"
	"github.com/risinghq/botkit/messaging"
)

const libraryIndex = "stickers.json"

var (
	errNoWords    = errors.New("write its picture, its name and what it is about")
	errNotSticker = errors.New("the picture is not a WebP file")
)

// library is the folder of stickers that the operator prepared. Its index has the last
// word on their names, so nobody renames or deletes them from a chat or the website.
type library struct {
	ids []int64
	// list is for the guide, which the API reads from its cache.
	list string
}

type libraryEntry struct {
	// Picture is the path of a WebP file in the folder.
	Picture string `json:"picture"`
	Name    string `json:"name"`
	About   string `json:"about"`
}

func (l *library) has(id int64) bool { return slices.Contains(l.ids, id) }

// refuse tells why the bot does not change a sticker of the library.
func (l *library) refuse(id int64) error {
	if !l.has(id) {
		return nil
	}

	return messaging.Refuse("%s belongs to the library. Change it in the %s of the library.", (&kept{id: id}).number(), libraryIndex)
}

// guide is what the model reads of the library, or "" without one.
func (l *library) guide() string {
	if l.list == "" {
		return ""
	}

	return "\n- These are always in the list, picked by your operator:" + l.list
}

// openLibrary puts the stickers of a folder on the shelf. Without a folder the library
// is empty.
func openLibrary(ctx context.Context, shelf shelf, folder string) (library, error) {
	if folder == "" {
		return library{}, nil
	}

	root, err := os.OpenRoot(folder)
	if err != nil {
		return library{}, fmt.Errorf("open the library: %w", err)
	}
	defer root.Close() //nolint:errcheck // it was only read.

	index, err := root.ReadFile(libraryIndex)
	if err != nil {
		return library{}, fmt.Errorf("open the library: %w", err)
	}

	var entries []libraryEntry

	err = json.Unmarshal(index, &entries)
	if err != nil {
		return library{}, fmt.Errorf("read %s: %w", libraryIndex, err)
	}

	var (
		opened library
		list   strings.Builder
	)

	for _, entry := range entries {
		one, err := entry.shelve(ctx, shelf, root)
		if err != nil {
			return library{}, fmt.Errorf("sticker %q: %w", entry.Picture, err)
		}

		opened.ids = append(opened.ids, one.id)
		list.WriteString("\n" + one.line())
	}

	opened.list = list.String()

	return opened, nil
}

func (e libraryEntry) shelve(ctx context.Context, shelf shelf, root *os.Root) (kept, error) {
	if e.Picture == "" || e.Name == "" || e.About == "" {
		return kept{}, errNoWords
	}

	picture, err := root.ReadFile(e.Picture)
	if err != nil {
		return kept{}, fmt.Errorf("read the picture: %w", err)
	}

	if http.DetectContentType(picture) != media.StickerMIME {
		return kept{}, errNotSticker
	}

	made := messaging.Sticker{Data: picture, Animated: isAnimated(picture)}

	one, err := shelf.add(ctx, kept{name: e.Name, at: time.Now()}, made)
	if err != nil {
		return kept{}, err
	}

	one.about = e.About

	return one, shelf.describe(ctx, one.id, one.name, one.about)
}
