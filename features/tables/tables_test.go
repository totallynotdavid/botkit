package tables_test

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/png" // registers the decoder of the pictures.
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

func newRoom(t *testing.T) *botkittest.Room {
	t.Helper()

	return botkittest.NewServer(t, botkit.Bot{
		Name: "drawer", Platforms: []messaging.Platform{discord.Platform()},
		Modules: []module.New{botkittest.Puppet, tables.New},
	})
}

type table struct {
	Title   string     `json:"title"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Note    string     `json:"note"`
}

// drawn is the size of the picture that the bot sends for a table.
func drawn(t *testing.T, room *botkittest.Room, asked table) image.Point {
	t.Helper()

	input, err := json.Marshal(asked)
	if err != nil {
		t.Fatal(err)
	}

	got := room.Write("ana", "use send_table "+string(input))
	if len(got.Messages) != 2 || got.Messages[0].Image == nil {
		t.Fatalf("%s: the bot sent %+v, want a picture and what the tool said", asked.Title, got.Messages)
	}

	picture := got.Messages[0].Image.Data

	config, _, err := image.DecodeConfig(bytes.NewReader(picture))
	if err != nil {
		t.Fatalf("%s: %v", asked.Title, err)
	}

	return image.Pt(config.Width, config.Height)
}

func TestAnAISendsATable(t *testing.T) {
	t.Parallel()

	room := newRoom(t)
	small := table{
		Title: "Precios 🐟", Columns: []string{"Lugar", "Precio"}, Rows: [][]string{{"*La* #Mar $x$", "S/ 90"}},
	}
	size := drawn(t, room, small)

	small.Rows = [][]string{{"La Mar", "S/ 90"}, {"Punto Azul", "S/ 55"}}
	if taller := drawn(t, room, small); taller.Y <= size.Y {
		t.Errorf("two rows are %v, one is %v: want it taller", taller, size)
	}

	drawn(t, room, table{
		Title: "Perú", Note: "Fuente: Wikipedia",
		Rows: [][]string{{"Capital", "Lima"}, {"Moneda", "Sol (S/)"}, {"Idiomas", "Español, quechua, aimara y otras lenguas originarias"}},
	})

	// The widest table that is allowed still fits in a picture.
	row := []string{"https://example.com/" + strings.Repeat("a", 60), "Recomendaciones", "Una explicación que ocupa varias líneas", "4", "5", "sí"}
	drawn(t, room, table{
		Title: "Seis", Columns: []string{"Enlace", "B", "C", "D", "E", "F"}, Rows: [][]string{row, row, row},
	})
}

func TestATableThatNobodyCouldRead(t *testing.T) {
	t.Parallel()

	room := newRoom(t)

	for input, want := range map[string]string{
		`{"title": " ", "columns": ["a"], "rows": [["1"]]}`:                                             "error: The title must have",
		`{"title": "a", "columns": ["a"], "rows": []}`:                                                  "error: A table has 1 to 20 rows.",
		`{"title": "a", "columns": [], "rows": [[]]}`:                                                   "error: A table has 1 to 6 columns.",
		`{"title": "a", "columns": ["a", "b"], "rows": [["1"]]}`:                                        "error: Every row must have 2 cells.",
		`{"title": "a", "columns": [], "rows": [["1"], []]}`:                                            "error: Every row must have 1 cells.",
		`{"title": "a", "columns": ["a"], "rows": [["` + strings.Repeat("a", 121) + `"]]}`:              "error: A cell must have",
		`{"title": "a", "columns": ["a"], "rows": [["1"]], "note": "` + strings.Repeat("a", 201) + `"}`: "error: The note must have",
	} {
		if text := room.Write("ana", "use send_table "+input).Text(); !strings.HasPrefix(text, want) {
			t.Errorf("%.60s: the tool said %q, want %q", input, text, want)
		}
	}
}
