package module

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const switchesSchema = `
CREATE TABLE IF NOT EXISTS module_switches (
    module TEXT PRIMARY KEY
);
`

// ErrNoFeature is the error for a name that no module of the bot has.
var ErrNoFeature = errors.New("the bot has no such feature")

// Feature is a named Module, as the operator sees it.
type Feature struct {
	Name, About string
	// Of is the feature that this one is a part of, or empty.
	Of string
	// Fixed features cannot be switched off.
	Fixed bool
	// Needs is what the operator has to set before the feature can run, or empty.
	Needs string
	// On is what the operator chose. A part of a feature that is off does not run
	// either.
	On bool
}

// runs reports whether the feature itself lets it run, given that the operator
// switched it off or not.
func (f Feature) runs(isOff bool) bool { return f.Needs == "" && (f.Fixed || !isOff) }

// Switches turn the named modules of a bot off and on, for all of its chats. The
// database holds those that are off, so a new module starts on.
type Switches struct {
	database *sql.DB

	mu       sync.RWMutex
	off      map[string]bool
	features []Feature
}

func openSwitches(ctx context.Context, database *sql.DB) (*Switches, error) {
	_, err := database.ExecContext(ctx, switchesSchema)
	if err != nil {
		return nil, fmt.Errorf("create the table of switches: %w", err)
	}

	rows, err := database.QueryContext(ctx, `SELECT module FROM module_switches`)
	if err != nil {
		return nil, fmt.Errorf("read the switches: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what matters.

	switches := &Switches{database: database, off: map[string]bool{}}

	for rows.Next() {
		var name string

		err := rows.Scan(&name)
		if err != nil {
			return nil, fmt.Errorf("read a switch: %w", err)
		}

		switches.off[name] = true
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the switches: %w", err)
	}

	return switches, nil
}

// List is the features of the bot, each before its parts.
func (s *Switches) List() []Feature {
	s.mu.RLock()
	defer s.mu.RUnlock()

	features := slices.Clone(s.features)
	for index := range features {
		features[index].On = features[index].runs(s.off[features[index].Name])
	}

	return features
}

// On reports whether the feature called name runs now. A part does not run while
// the feature that it belongs to is off.
func (s *Switches) On(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for name != "" {
		index := slices.IndexFunc(s.features, func(one Feature) bool { return one.Name == name })
		if index < 0 || !s.features[index].runs(s.off[name]) {
			return false
		}

		name = s.features[index].Of
	}

	return true
}

// Set turns the feature called name on or off, from the next message on. It refuses
// for one that has no choice.
func (s *Switches) Set(ctx context.Context, name string, isOn bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := slices.IndexFunc(s.features, func(one Feature) bool { return one.Name == name })
	if index < 0 {
		return ErrNoFeature
	}

	if s.features[index].Fixed {
		return messaging.Refuse("This feature is always on.")
	}

	if needs := s.features[index].Needs; needs != "" {
		return messaging.Refuse("This feature needs %s.", needs)
	}

	query := `INSERT OR IGNORE INTO module_switches (module) VALUES (?)`
	if isOn {
		query = `DELETE FROM module_switches WHERE module = ?`
	}

	_, err := s.database.ExecContext(ctx, query, name)
	if err != nil {
		return fmt.Errorf("save the switch of %s: %w", name, err)
	}

	s.off[name] = !isOn

	return nil
}

// gate reports whether a module runs now.
type gate func() bool

func always() bool { return true }

// gate adds a module to the features, and returns its gate. A module without a
// name runs whenever the one it is a part of does.
func (s *Switches) gate(built *Module, whole string, open gate) gate {
	if built.Name == "" {
		if built.Needs != "" || built.Fixed {
			panic("module: a module that is Fixed or Needs something has to have a name")
		}

		return open
	}

	if slices.ContainsFunc(s.features, func(one Feature) bool { return one.Name == built.Name }) {
		panic(fmt.Sprintf("module: two modules are called %q", built.Name))
	}

	feature := Feature{Name: built.Name, About: built.About, Of: whole, Fixed: built.Fixed, Needs: built.Needs}
	s.features = append(s.features, feature)

	return func() bool {
		s.mu.RLock()
		isOff := s.off[feature.Name]
		s.mu.RUnlock()

		return feature.runs(isOff) && open()
	}
}

func (g gate) listener(built *Module) listener {
	wants := built.Wants

	return listener{
		wants:  func(msg messaging.Message) bool { return g() && (wants == nil || wants(msg)) },
		handle: built.OnMessage,
	}
}

func (g gate) screen(look screen) screen {
	return func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (bool, error) {
		if !g() {
			return true, nil
		}

		return look(ctx, msg, chat)
	}
}

func (g gate) overhear(read func(context.Context, messaging.Overheard) error) func(context.Context, messaging.Overheard) error {
	return func(ctx context.Context, heard messaging.Overheard) error {
		if !g() {
			return nil
		}

		return read(ctx, heard)
	}
}

func (g gate) onJoin(
	greet func(context.Context, messaging.MemberJoined, *messaging.Chat) error,
) func(context.Context, messaging.MemberJoined, *messaging.Chat) error {
	return func(ctx context.Context, join messaging.MemberJoined, chat *messaging.Chat) error {
		if !g() {
			return nil
		}

		return greet(ctx, join, chat)
	}
}

func (g gate) job(job Job) Job {
	if job.Always {
		return job
	}

	run := job.Run
	job.Run = func(ctx context.Context, transport messaging.Transport, now time.Time) error {
		if !g() {
			return nil
		}

		return run(ctx, transport, now)
	}

	return job
}

func (g gate) hook(hook Hook) Hook {
	handle := hook.Handle
	hook.Handle = func(request *http.Request, transport messaging.Transport) (Response, error) {
		if !g() {
			return Response{Status: http.StatusNotFound, Body: map[string]string{"error": "This feature is switched off."}}, nil
		}

		return handle(request, transport)
	}

	return hook
}
