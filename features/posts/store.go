package posts

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/posts/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// post is a message the bot sends on a schedule.
type post struct {
	id        int64
	community messaging.Address
	channel   messaging.Address
	// place is how a person reads channel.
	place  string
	plan   schedule
	text   string
	author messaging.Address
	next   time.Time
}

// placeFrom names where the post goes for a person in chat.
func (p *post) placeFrom(chat messaging.Address) string {
	switch {
	case p.channel == chat:
		return "this chat"
	case p.place == "":
		return "another chat"
	default:
		return p.place
	}
}

// store keeps the posts and the clock they follow. The job and the commands use
// it at the same time.
type store struct {
	database *sql.DB
	queries  *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create posts tables: %w", err)
	}

	// Databases of v0.0.1 have the table without it.
	err = module.AddColumn(ctx, database, "posts", "place", "TEXT NOT NULL DEFAULT ''")
	if err != nil {
		return nil, fmt.Errorf("update posts table: %w", err)
	}

	return &store{database: database, queries: tables.New(database)}, nil
}

// zone is UTC until the community sets one.
func (s *store) zone(ctx context.Context, community messaging.Address) (*time.Location, error) {
	zone, set, err := s.chosenZone(ctx, community)
	if err != nil || set {
		return zone, err
	}

	return time.UTC, nil
}

func (s *store) chosenZone(ctx context.Context, community messaging.Address) (zone *time.Location, set bool, err error) {
	name, err := s.queries.ZoneOf(ctx, community)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, fmt.Errorf("read timezone of community %s: %w", community, err)
	}

	zone, err = time.LoadLocation(name)
	if err != nil {
		return nil, false, fmt.Errorf("load timezone of community %s: %w", community, err)
	}

	return zone, true, nil
}

// setZone changes the clock the community's posts follow, from now on.
func (s *store) setZone(ctx context.Context, community messaging.Address, zone *time.Location, now time.Time) error {
	posts, err := s.posts(ctx, community)
	if err != nil {
		return err
	}

	err = module.Together(ctx, s.database, func(change *sql.Tx) error {
		queries := tables.New(change)

		err := queries.SetZone(ctx, tables.SetZoneParams{Community: community, Zone: zone.String()})
		if err != nil {
			return fmt.Errorf("save the timezone: %w", err)
		}

		for i := range posts {
			planned := &posts[i]

			err = queries.PlanPost(ctx, tables.PlanPostParams{ID: planned.id, NextAt: planned.plan.next(now, zone).Unix()})
			if err != nil {
				return fmt.Errorf("move post %d: %w", planned.id, err)
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("change timezone of community %s: %w", community, err)
	}

	return nil
}

func (s *store) add(ctx context.Context, planned post) (int64, error) {
	number, err := s.queries.AddPost(ctx, tables.AddPostParams{
		Community: planned.community, Channel: planned.channel, Place: planned.place,
		Schedule: planned.plan.String(), Text: planned.text, Author: planned.author, NextAt: planned.next.Unix(),
	})
	if err != nil {
		return 0, fmt.Errorf("save post: %w", err)
	}

	return number, nil
}

// remove reports whether the community had the post.
func (s *store) remove(ctx context.Context, community messaging.Address, id int64) (bool, error) {
	removed, err := s.queries.RemovePost(ctx, tables.RemovePostParams{Community: community, ID: id})
	if err != nil {
		return false, fmt.Errorf("remove post %d: %w", id, err)
	}

	return removed > 0, nil
}

func (s *store) posts(ctx context.Context, community messaging.Address) ([]post, error) {
	rows, err := s.queries.PostsOf(ctx, community)
	if err != nil {
		return nil, fmt.Errorf("list posts: %w", err)
	}

	return postsFrom(rows)
}

// due returns every community's posts planned for now or earlier.
func (s *store) due(ctx context.Context, now time.Time) ([]post, error) {
	rows, err := s.queries.DuePosts(ctx, now.Unix())
	if err != nil {
		return nil, fmt.Errorf("list due posts: %w", err)
	}

	return postsFrom(rows)
}

func postsFrom(rows []tables.Post) ([]post, error) {
	found := make([]post, 0, len(rows))

	for i := range rows {
		row := &rows[i]

		plan, _, err := parseSchedule(row.Schedule)
		if err != nil {
			return nil, fmt.Errorf("read schedule of post %d: %w", row.ID, err)
		}

		found = append(found, post{
			id: row.ID, community: row.Community, channel: row.Channel, place: row.Place, plan: plan,
			text: row.Text, author: row.Author, next: time.Unix(row.NextAt, 0),
		})
	}

	return found, nil
}

// move changes when the post is next due, unless something else moved or
// removed it since planned was read. It reports whether it did.
func (s *store) move(ctx context.Context, planned post, next time.Time) (bool, error) {
	moved, err := s.queries.PlanPostOnce(ctx, tables.PlanPostOnceParams{
		ID: planned.id, Was: planned.next.Unix(), NextAt: next.Unix(),
	})
	if err != nil {
		return false, fmt.Errorf("move post %d: %w", planned.id, err)
	}

	return moved > 0, nil
}

// unplan drops the posts to a place that was deleted.
func unplan(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	err := tables.New(change).RemovePostsTo(ctx, place)
	if err != nil {
		return fmt.Errorf("remove the posts to a deleted place: %w", err)
	}

	return nil
}

// follow keeps a chat's posts listed where the chat now is.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	queries := tables.New(change)

	err := errors.Join(
		queries.MovePosts(ctx, tables.MovePostsParams{Target: move.To, Source: move.From, Chat: move.Chat}),
		queries.CopyZone(ctx, tables.CopyZoneParams{Target: string(move.To), Source: move.From}))
	if err != nil {
		return fmt.Errorf("move posts: %w", err)
	}

	if move.From != move.Chat {
		return nil
	}

	err = queries.RemoveZoneOf(ctx, move.From)
	if err != nil {
		return fmt.Errorf("remove a moved timezone: %w", err)
	}

	return nil
}
