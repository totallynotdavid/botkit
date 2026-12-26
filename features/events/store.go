package events

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"encoding/json"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/events/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

type event struct {
	id        int64
	community messaging.Address
	title     string
	start     time.Time
	remind    time.Time
}

type answer struct {
	id      int64
	event   int64
	address messaging.Address
	// chat is where the person wrote it, and mention is how to name them there.
	chat     messaging.Address
	mention  string
	going    bool
	reminded bool
}

type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create event tables: %w", err)
	}

	return &store{queries: tables.New(database)}, nil
}

func (s *store) add(ctx context.Context, made event) (int64, error) {
	number, err := s.queries.AddEvent(ctx, tables.AddEventParams{
		Community: made.community, Title: made.title, Zone: made.start.Location().String(),
		StartsAt: made.start.Unix(), RemindAt: made.remind.Unix(),
	})
	if err != nil {
		return 0, fmt.Errorf("add event in %s: %w", made.community, err)
	}

	return number, nil
}

func (s *store) remove(ctx context.Context, number int64) error {
	err := s.queries.RemoveEvent(ctx, number)
	if err != nil {
		return fmt.Errorf("remove event %d: %w", number, err)
	}

	return nil
}

// forget removes the events that started before then.
func (s *store) forget(ctx context.Context, then time.Time) error {
	err := s.queries.RemoveEventsBefore(ctx, then.Unix())
	if err != nil {
		return fmt.Errorf("remove past events: %w", err)
	}

	return nil
}

// upcoming returns the events of communities that start after now, the first
// one first.
func (s *store) upcoming(ctx context.Context, communities []messaging.Address, now time.Time) ([]event, error) {
	list, err := json.Marshal(communities)
	if err != nil {
		return nil, fmt.Errorf("list communities: %w", err)
	}

	rows, err := s.queries.UpcomingEvents(ctx, tables.UpcomingEventsParams{Now: now.Unix(), Communities: string(list)})
	if err != nil {
		return nil, fmt.Errorf("list upcoming events: %w", err)
	}

	return eventsFrom(rows)
}

// due returns the events whose reminder has come.
func (s *store) due(ctx context.Context, now time.Time) ([]event, error) {
	rows, err := s.queries.DueEvents(ctx, now.Unix())
	if err != nil {
		return nil, fmt.Errorf("list due events: %w", err)
	}

	return eventsFrom(rows)
}

func eventsFrom(rows []tables.Event) ([]event, error) {
	found := make([]event, 0, len(rows))

	for _, row := range rows {
		zone, err := time.LoadLocation(row.Zone)
		if err != nil {
			return nil, fmt.Errorf("load timezone of event %d: %w", row.ID, err)
		}

		found = append(found, event{
			id: row.ID, community: row.Community, title: row.Title,
			start: time.Unix(row.StartsAt, 0).In(zone), remind: time.Unix(row.RemindAt, 0),
		})
	}

	return found, nil
}

func (s *store) answer(ctx context.Context, given answer) error {
	err := s.queries.SaveAnswer(ctx, tables.SaveAnswerParams{
		Event: given.event, Address: given.address, Chat: given.chat, Mention: given.mention,
		Going: given.going, Reminded: given.reminded,
	})
	if err != nil {
		return fmt.Errorf("save the answer of %s to event %d: %w", given.address, given.event, err)
	}

	return nil
}

// answers returns what every account answered to an event, oldest first.
func (s *store) answers(ctx context.Context, number int64) ([]answer, error) {
	rows, err := s.queries.AnswersTo(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("list answers to event %d: %w", number, err)
	}

	given := make([]answer, 0, len(rows))
	for _, row := range rows {
		given = append(given, answer{
			id: row.ID, event: row.Event, address: row.Address, chat: row.Chat, mention: row.Mention,
			going: row.Going, reminded: row.Reminded,
		})
	}

	return given, nil
}

// markReminded reports whether the answer still stood as it was.
func (s *store) markReminded(ctx context.Context, number int64, reminded bool) (bool, error) {
	changed, err := s.queries.MarkReminded(ctx, tables.MarkRemindedParams{ID: number, Reminded: reminded})
	if err != nil {
		return false, fmt.Errorf("mark answer %d: %w", number, err)
	}

	return changed > 0, nil
}

// follow keeps the events of a group that was a community of its own when it
// joins another. What a community planned stays there when a chat leaves it.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	if move.From != move.Chat {
		return nil
	}

	err := tables.New(change).MoveEvents(ctx, tables.MoveEventsParams{Target: move.To, Source: move.From})
	if err != nil {
		return fmt.Errorf("move events: %w", err)
	}

	return nil
}

// forgetChat keeps the answers from a chat that is gone. Nobody can be reminded
// there.
func forgetChat(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).ForgetChat(ctx, chat)
	if err != nil {
		return fmt.Errorf("forget where people answered: %w", err)
	}

	return nil
}
