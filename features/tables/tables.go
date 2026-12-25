// Package tables is the module that lets an AI answer with a table drawn as a
// picture, since a chat does not line up columns of text.
//
// It needs typst and prlimit.
package tables

import (
	"context"
	_ "embed" // embeds the document that draws a table.
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/internal/typst"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	moduleName = "tables"
	about      = "Sends comparisons as a picture of a table."

	maxColumns = 6
	maxRows    = 20
	maxTitle   = 80
	maxCell    = 120
	maxNote    = 200

	tooLarge = "The picture is too large. Use fewer rows or shorter cells."
)

//go:embed table.typ
var document string

type tables struct {
	runner *typst.Runner
}

// New is a module.New. Without typst and prlimit on PATH the module offers
// nothing.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	runner, err := typst.New("typst", "", typst.DefaultLimits())
	if errors.Is(err, exec.ErrNotFound) {
		host.Log.InfoContext(ctx, "tables disabled", "error", err)

		return module.Module{Name: moduleName, About: about, Needs: "typst and prlimit on the server"}, nil
	}

	if err != nil {
		return module.Module{}, fmt.Errorf("set up tables: %w", err)
	}

	feature := &tables{runner: runner.WithSystemFonts()}

	return module.Module{Name: moduleName, About: about, Tools: []module.Tool{{
		Name: "send_table",
		Description: "Send a table as a picture, when the answer compares several things over the same points, " +
			"or lists several facts of one thing. A sentence or a short list needs no table. " +
			"The chat sees the picture: add one sentence at most, and nothing that is in it.",
		Place: module.InBoth,
		Run:   module.Takes(feature.send),
	}}}, nil
}

type table struct {
	Title   string     `about:"A short title"                                                                                                              json:"title"`
	Columns []string   `about:"The names of the columns, at most 6. Leave them empty for the facts of one thing, where each row is the fact and its value" json:"columns"`
	Rows    [][]string `about:"The rows, at most 20, each with one short plain text for every column"                                                      json:"rows"`
	Note    string     `about:"A line under the table, such as where the numbers come from"                                                                json:"note"    optional:"true"`
}

func (t *tables) send(ctx context.Context, req module.Request, asked table) (string, error) {
	err := asked.check()
	if err != nil {
		return "", err
	}

	// A nil slice would reach the document as none, which has no length.
	if asked.Columns == nil {
		asked.Columns = []string{}
	}

	data, err := json.Marshal(asked)
	if err != nil {
		return "", fmt.Errorf("encode the table: %w", err)
	}

	picture, err := t.runner.Render(ctx, document, map[string]string{"table.json": string(data)})
	if errors.Is(err, typst.ErrTooLarge) || errors.Is(err, typst.ErrLimit) {
		return "", messaging.Refuse(tooLarge)
	}

	if err != nil {
		return "", fmt.Errorf("draw the table: %w", err)
	}

	err = req.Chat.SendImage(ctx, messaging.Image{Data: picture, MIME: "image/png"})
	if err != nil {
		return "", fmt.Errorf("send the table: %w", err)
	}

	return "Sent.", nil
}

// check refuses a table that would not be readable in a chat.
func (t table) check() error {
	if strings.TrimSpace(t.Title) == "" || utf8.RuneCountInString(t.Title) > maxTitle {
		return messaging.Refuse("The title must have 1 to %d characters.", maxTitle)
	}

	if utf8.RuneCountInString(t.Note) > maxNote {
		return messaging.Refuse("The note must have at most %d characters.", maxNote)
	}

	if len(t.Rows) == 0 || len(t.Rows) > maxRows {
		return messaging.Refuse("A table has 1 to %d rows.", maxRows)
	}

	return t.checkCells()
}

func (t table) checkCells() error {
	width := len(t.Columns)
	if width == 0 {
		width = len(t.Rows[0])
	}

	if width == 0 || width > maxColumns {
		return messaging.Refuse("A table has 1 to %d columns.", maxColumns)
	}

	if slices.ContainsFunc(t.Rows, func(row []string) bool { return len(row) != width }) {
		return messaging.Refuse("Every row must have %d cells.", width)
	}

	cells := slices.Concat(append(t.Rows, t.Columns)...)
	if slices.ContainsFunc(cells, func(cell string) bool { return utf8.RuneCountInString(cell) > maxCell }) {
		return messaging.Refuse("A cell must have at most %d characters.", maxCell)
	}

	return nil
}
