package connect

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/connect/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// community is one side of a connection.
type community struct {
	community messaging.Address
	// chat is where its admin connected it, and where it gets notices.
	chat messaging.Address
	name string
}

// connection is seen from the side that confirmed it.
type connection struct {
	own   community
	other community
}

// store keeps which communities are connected.
type store struct {
	database *sql.DB
	queries  *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create connection tables: %w", err)
	}

	return &store{database: database, queries: tables.New(database)}, nil
}

// issue replaces the code of owner, and any claim to the earlier one.
func (s *store) issue(ctx context.Context, owner community, code string, expires time.Time) error {
	err := s.queries.IssueCode(ctx, tables.IssueCodeParams{
		Community: owner.community, Chat: owner.chat, Name: owner.name, Code: code, ExpiresAt: expires.Unix(),
	})
	if err != nil {
		return fmt.Errorf("save connection code of %s: %w", owner.community, err)
	}

	return nil
}

// claim records that claimant wrote code and returns the community that asked
// for it, which then has until expires to confirm. The result is nil when the
// code is not valid at now. Writing one's own code claims nothing.
func (s *store) claim(
	ctx context.Context, claimant community, code string, now, expires time.Time,
) (*community, error) {
	owner, err := s.queries.ClaimCode(ctx, tables.ClaimCodeParams{
		Claimant: string(claimant.community), Chat: string(claimant.chat), Name: claimant.name,
		Code: code, Now: now.Unix(), Expires: expires.Unix(),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // the caller reads nil as "no such code".
	}

	if err != nil {
		return nil, fmt.Errorf("claim connection code for %s: %w", claimant.community, err)
	}

	return &community{community: owner.Community, chat: owner.Chat, name: owner.Name}, nil
}

// confirm connects owner to the community that claimed its code, and spends the
// code. The result is nil when there is no valid claim at now.
func (s *store) confirm(ctx context.Context, owner messaging.Address, now time.Time) (*connection, error) {
	var made *connection

	err := module.Together(ctx, s.database, func(change *sql.Tx) error {
		queries := tables.New(change)

		spent, err := queries.SpendClaimedCode(ctx, tables.SpendClaimedCodeParams{Community: owner, Now: now.Unix()})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("spend the code: %w", err)
		}

		made = &connection{
			own: community{community: spent.Community, chat: spent.Chat, name: spent.Name},
			other: community{
				community: messaging.Address(spent.ClaimedBy), chat: messaging.Address(spent.ClaimedChat),
				name: spent.ClaimedName,
			},
		}

		return errors.Join(
			save(ctx, queries, made.own.community, made.other), save(ctx, queries, made.other.community, made.own))
	})
	if err != nil {
		return nil, fmt.Errorf("confirm connection of %s: %w", owner, err)
	}

	return made, nil
}

// save records other as connected to own.
func save(ctx context.Context, queries *tables.Queries, own messaging.Address, other community) error {
	err := queries.Connect(ctx, tables.ConnectParams{
		Community: own, Other: other.community, Chat: other.chat, Name: other.name,
	})
	if err != nil {
		return fmt.Errorf("connect %s to %s: %w", own, other.community, err)
	}

	return nil
}

// connections returns the communities connected to own, oldest first.
func (s *store) connections(ctx context.Context, own messaging.Address) ([]community, error) {
	rows, err := s.queries.ConnectionsOf(ctx, own)
	if err != nil {
		return nil, fmt.Errorf("list connections of %s: %w", own, err)
	}

	connected := make([]community, 0, len(rows))
	for _, row := range rows {
		connected = append(connected, community{community: row.Other, chat: row.Chat, name: row.Name})
	}

	return connected, nil
}

// disconnect ends the connection on both sides and returns the name that other
// knew own by.
func (s *store) disconnect(ctx context.Context, own, other messaging.Address) (string, error) {
	var name string

	err := module.Together(ctx, s.database, func(change *sql.Tx) error {
		queries := tables.New(change)

		var err error

		name, err = queries.Disconnect(ctx, tables.DisconnectParams{Community: other, Other: own})
		if err != nil {
			return fmt.Errorf("remove it from the other side: %w", err)
		}

		_, err = queries.Disconnect(ctx, tables.DisconnectParams{Community: own, Other: other})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("remove it from this side: %w", err)
		}

		return nil
	})
	if err != nil {
		return "", fmt.Errorf("disconnect %s from %s: %w", own, other, err)
	}

	return name, nil
}

// saveFeed records feed as one of own.
func (s *store) saveFeed(ctx context.Context, own messaging.Address, feed messaging.Entity) error {
	err := s.queries.SaveFeed(ctx, tables.SaveFeedParams{Community: own, Feed: feed.Address, Name: feed.Name})
	if err != nil {
		return fmt.Errorf("connect %s to feed %s: %w", own, feed.Address, err)
	}

	return nil
}

func (s *store) removeFeed(ctx context.Context, own, feed messaging.Address) error {
	err := s.queries.RemoveFeed(ctx, tables.RemoveFeedParams{Community: own, Feed: feed})
	if err != nil {
		return fmt.Errorf("disconnect %s from feed %s: %w", own, feed, err)
	}

	return nil
}

// feeds returns the feeds of own, oldest first. Name is what a list shows.
func (s *store) feeds(ctx context.Context, own messaging.Address) ([]messaging.Entity, error) {
	rows, err := s.queries.FeedsOf(ctx, own)
	if err != nil {
		return nil, fmt.Errorf("list feeds of %s: %w", own, err)
	}

	feeds := make([]messaging.Entity, 0, len(rows))
	for _, row := range rows {
		feeds = append(feeds, messaging.Entity{Address: row.Feed, Name: row.Name})
	}

	return feeds, nil
}

// end ends the connections to and from a place that was deleted: a community, or
// the feed of one.
func end(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	queries := tables.New(change)

	err := errors.Join(
		queries.EndConnectionsOf(ctx, place), queries.EndCodesOf(ctx, place),
		queries.EndFeedsOf(ctx, place), queries.EndFeed(ctx, place))
	if err != nil {
		return fmt.Errorf("end the connections of a deleted place: %w", err)
	}

	return nil
}

// follow ends the connections of a group that joins a community. The other side
// agreed with the admins of one group, and not with those of the community. The
// same goes for whoever let the group use a feed. A group that leaves a
// community takes none of its connections.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	if move.From != move.Chat {
		return nil
	}

	queries := tables.New(change)

	err := errors.Join(
		queries.EndConnectionsOf(ctx, move.From), queries.EndCodesOf(ctx, move.From),
		queries.EndFeedsOf(ctx, move.From))
	if err != nil {
		return fmt.Errorf("end the connections of a moved group: %w", err)
	}

	return nil
}
