package azumi

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	_ "embed" // for the page of the stickers.
	"fmt"
	"html/template"
	"regexp"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/github"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// A larger gallery would take minutes to send, and be slow to open.
	maxGallery      = 150
	maxGalleryBytes = 20 << 20

	maxSlug = 40
)

//go:embed gallery.html
var galleryHTML string

//nolint:gochecknoglobals // it is parsed once and never changes.
var galleryPage = template.Must(template.New("gallery").Parse(galleryHTML))

var notInSlug = regexp.MustCompile(`[^a-z0-9]+`)

// gallery is a web page of stickers.
type gallery struct {
	files []github.File
	shown int
	// left is how many stickers had no room.
	left int
}

// shot is a sticker on the page.
type shot struct {
	Path, Name, About string
}

// gallery makes a page of the newest stickers that fit.
func (s shelf) gallery(ctx context.Context, title string, now time.Time) (gallery, error) {
	fitting, err := s.fitting(ctx)
	if err != nil {
		return gallery{}, err
	}

	if len(fitting) == 0 {
		return gallery{}, messaging.Refuse("There are no stickers to publish yet.")
	}

	var total int

	err = s.database.QueryRowContext(ctx, `SELECT count(*) FROM azumi_stickers`).Scan(&total)
	if err != nil {
		return gallery{}, fmt.Errorf("count the stickers: %w", err)
	}

	page := gallery{shown: len(fitting), left: total - len(fitting)}
	shots := make([]shot, 0, len(fitting))

	for _, id := range fitting {
		one, made, err := s.take(ctx, id)
		if err != nil {
			return gallery{}, err
		}

		path := "stickers/" + slug(&one) + ".webp"
		page.files = append(page.files, github.File{Path: path, Data: made.Data})
		shots = append(shots, shot{Path: path, Name: one.title(), About: cmp.Or(one.about, one.title())})
	}

	var html bytes.Buffer

	err = galleryPage.Execute(&html, map[string]any{
		"Title": cmp.Or(strings.TrimSpace(title), "Our stickers"), "Count": counted(len(shots), "sticker"),
		"Changed": now.Format("2 January 2006"), "Stickers": shots,
	})
	if err != nil {
		return gallery{}, fmt.Errorf("write the page of the stickers: %w", err)
	}

	page.files = append(page.files, github.File{Path: "index.html", Data: html.Bytes()})

	return page, nil
}

// fitting lists the newest stickers that a page has room for.
func (s shelf) fitting(ctx context.Context) ([]int64, error) {
	found, err := module.Read(ctx, s.database, func(rows *sql.Rows) (int64, error) {
		var id int64

		err := rows.Scan(&id)

		return id, err
	}, `
SELECT id FROM (SELECT id, sum(length(picture)) OVER (ORDER BY id DESC) AS size FROM azumi_stickers)
WHERE size <= ? ORDER BY id DESC LIMIT ?`, maxGalleryBytes, maxGallery)
	if err != nil {
		return nil, fmt.Errorf("choose the stickers of the page: %w", err)
	}

	return found, nil
}

// slug names the file of a sticker. The number keeps two of the same name apart.
func slug(one *kept) string {
	words := strings.Trim(cut(notInSlug.ReplaceAllString(strings.ToLower(one.title()), "-"), maxSlug), "-")

	return strings.TrimPrefix(words+"-"+one.number(), "-")
}
