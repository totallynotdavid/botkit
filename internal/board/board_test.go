package board_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/risinghq/botkit/internal/board"
)

func noon() time.Time { return time.Date(2026, time.March, 2, 12, 0, 0, 0, time.UTC) }

// serve is a board that sends body. It counts the requests.
func serve(t *testing.T, body string) (string, *atomic.Int32) {
	t.Helper()

	var asked atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		asked.Add(1)

		if request.URL.Path != "/api/leaderboard" {
			t.Errorf("asked for %s", request.URL.Path)
		}

		_, err := writer.Write([]byte(body))
		if err != nil {
			t.Errorf("send the board: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	return server.URL, &asked
}

func TestStanding(t *testing.T) {
	t.Parallel()

	const five = `{"updatedAt": "2026-03-02T11:58:00.000Z", "projects": [
{"slug": "kite", "name": "Kite", "votes": 40}, {"slug": "loom", "name": "Loom", "votes": 40},
{"slug": "moss", "name": "Moss", "votes": 12}, {"slug": "nest", "name": "Nest", "votes": 9},
{"slug": "opal", "name": "Opal", "votes": 9, "stale": true}]}`

	counted := time.Date(2026, time.March, 2, 11, 58, 0, 0, time.UTC)
	top := func(gap int) *board.Place { return &board.Place{Names: []string{"Kite", "Loom"}, Votes: 40, Gap: gap} }
	middle := func(gap int) *board.Place { return &board.Place{Names: []string{"Moss"}, Votes: 12, Gap: gap} }

	for project, want := range map[string]board.Standing{
		"kite": {
			Name: "Kite", Votes: 40, Position: 1, IsTied: true, Of: 5, Total: 110, CountedAt: counted, IsCurrent: true,
			Chaser: middle(28),
		},
		"moss": {
			Name: "Moss", Votes: 12, Position: 3, Of: 5, Total: 110, CountedAt: counted, IsCurrent: true,
			Next: top(28), First: top(28),
			Chaser: &board.Place{Names: []string{"Nest", "Opal"}, Votes: 9, Gap: 3},
		},
		"opal": {
			Name: "Opal", Votes: 9, Position: 4, IsTied: true, Of: 5, Total: 110, CountedAt: counted,
			Next: middle(3), First: top(31),
		},
	} {
		address, _ := serve(t, five)

		got, err := board.New(address+"/", project).Standing(t.Context(), noon())
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s stands at %+v, want %+v", project, got, want)
		}
	}
}

func TestABoardThatCannotBeRead(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"no board":         `<html>`,
		"no projects":      `{"projects": []}`,
		"no votes":         `{"projects": [{"slug": "kite", "name": "Kite"}]}`,
		"negative votes":   `{"projects": [{"slug": "kite", "name": "Kite", "votes": -1}]}`,
		"other projects":   `{"projects": [{"slug": "loom", "name": "Loom", "votes": 4}]}`,
		"a broken project": `{"projects": [{"slug": "kite", "name": "Kite", "votes": 4}, {"name": "Loom", "votes": 4}]}`,
	} {
		address, _ := serve(t, body)

		_, err := board.New(address, "kite").Standing(t.Context(), noon())
		if err == nil {
			t.Errorf("%s: it was read", name)
		}
	}
}

func TestAReadingAnswersForAShortTime(t *testing.T) {
	t.Parallel()

	address, asked := serve(t, `{"live": false, "projects": [{"slug": "kite", "name": "Kite", "votes": 4}]}`)
	client := board.New(address, "kite")

	for _, later := range []time.Duration{0, 19 * time.Second, 20 * time.Second} {
		stands, err := client.Standing(t.Context(), noon().Add(later))
		if err != nil {
			t.Fatal(err)
		}

		if stands.IsCurrent {
			t.Error("an old count is told as a current one")
		}
	}

	if asked.Load() != 2 {
		t.Errorf("asked the board %d times, want 2", asked.Load())
	}
}

func TestSituation(t *testing.T) {
	t.Parallel()

	away := func(gap int) *board.Place { return &board.Place{Gap: gap} }

	for _, test := range []struct {
		stands board.Standing
		want   board.Situation
	}{
		{board.Standing{Next: away(4)}, board.PhotoFinish},
		{board.Standing{Next: away(5)}, board.WithinReach},
		{board.Standing{Next: away(24)}, board.WithinReach},
		{board.Standing{Next: away(25)}, board.FarBehind},
		{board.Standing{Chaser: away(15)}, board.LeadingChased},
		{board.Standing{IsTied: true, Chaser: away(90)}, board.LeadingChased},
		{board.Standing{Chaser: away(16)}, board.LeadingSafe},
		{board.Standing{}, board.LeadingSafe},
	} {
		if got := test.stands.Situation(); got != test.want {
			t.Errorf("%+v is situation %d, want %d", test.stands, got, test.want)
		}
	}
}
