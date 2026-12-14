package connect

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

// Times are Unix seconds. A connection is two rows, one for each side, and chat
// and name are those of other. Connections are pairs: what A agrees with B gives
// C nothing in A, even when B is connected to both. A community has at most one
// code. The first community to write it is claimed_by, and no other can write it
// after that, so the one that is confirmed is the one that was named.
const schema = `
CREATE TABLE IF NOT EXISTS connected_communities (
    community TEXT NOT NULL,
    other TEXT NOT NULL,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (community, other)
);

CREATE TABLE IF NOT EXISTS connection_codes (
    community TEXT PRIMARY KEY,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    code TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    claimed_by TEXT,
    claimed_chat TEXT,
    claimed_name TEXT
);

CREATE TABLE IF NOT EXISTS connected_feeds (
    community TEXT NOT NULL,
    feed TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (community, feed)
);
`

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
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create connection tables: %w", err)
	}

	return &store{db: database}, nil
}

// issue replaces the code of owner, and any claim to the earlier one.
func (s *store) issue(ctx context.Context, owner community, code string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO connection_codes (community, chat, name, code, expires_at) VALUES (?, ?, ?, ?, ?)`,
		owner.community, owner.chat, owner.name, code, expires.Unix())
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
	var owner community

	err := s.db.QueryRowContext(ctx, `
		UPDATE connection_codes SET
			expires_at = IIF(community = :claimant, expires_at, :expires),
			claimed_by = NULLIF(:claimant, community), claimed_chat = :chat, claimed_name = :name
		WHERE code = :code AND expires_at > :now AND claimed_by IS NULL
		RETURNING community, chat, name`,
		sql.Named("claimant", claimant.community), sql.Named("chat", claimant.chat), sql.Named("name", claimant.name),
		sql.Named("code", code), sql.Named("now", now.Unix()), sql.Named("expires", expires.Unix()),
	).Scan(&owner.community, &owner.chat, &owner.name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // the caller reads nil as "no such code".
	}

	if err != nil {
		return nil, fmt.Errorf("claim connection code for %s: %w", claimant.community, err)
	}

	return &owner, nil
}

// confirm connects owner to the community that claimed its code, and spends the
// code. The result is nil when there is no valid claim at now.
func (s *store) confirm(ctx context.Context, owner messaging.Address, now time.Time) (*connection, error) {
	var made *connection

	err := s.change(ctx, func(txn *sql.Tx) error {
		var found connection

		err := txn.QueryRowContext(ctx, `
			DELETE FROM connection_codes WHERE community = ? AND claimed_by IS NOT NULL AND expires_at > ?
			RETURNING community, chat, name, claimed_by, claimed_chat, claimed_name`, owner, now.Unix(),
		).Scan(&found.own.community, &found.own.chat, &found.own.name,
			&found.other.community, &found.other.chat, &found.other.name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("spend the code: %w", err)
		}

		made = &found

		return errors.Join(
			save(ctx, txn, found.own.community, found.other), save(ctx, txn, found.other.community, found.own))
	})
	if err != nil {
		return nil, fmt.Errorf("confirm connection of %s: %w", owner, err)
	}

	return made, nil
}

// save records other as connected to own. Two communities that connect again
// keep their place in the list.
func save(ctx context.Context, txn *sql.Tx, own messaging.Address, other community) error {
	_, err := txn.ExecContext(ctx, `
		INSERT INTO connected_communities (community, other, chat, name) VALUES (?, ?, ?, ?)
		ON CONFLICT(community, other) DO UPDATE SET chat = excluded.chat, name = excluded.name`,
		own, other.community, other.chat, other.name)
	if err != nil {
		return fmt.Errorf("connect %s to %s: %w", own, other.community, err)
	}

	return nil
}

// connections returns the communities connected to own, oldest first.
func (s *store) connections(ctx context.Context, own messaging.Address) (connected []community, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT other, chat, name FROM connected_communities WHERE community = ? ORDER BY rowid`, own)
	if err != nil {
		return nil, fmt.Errorf("list connections of %s: %w", own, err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var each community

		err = rows.Scan(&each.community, &each.chat, &each.name)
		if err != nil {
			return nil, fmt.Errorf("read connection of %s: %w", own, err)
		}

		connected = append(connected, each)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list connections of %s: %w", own, err)
	}

	return connected, nil
}

// disconnect ends the connection on both sides and returns the name that other
// knew own by.
func (s *store) disconnect(ctx context.Context, own, other messaging.Address) (string, error) {
	var name string

	err := s.change(ctx, func(txn *sql.Tx) error {
		err := txn.QueryRowContext(ctx, `
			DELETE FROM connected_communities WHERE community = ? AND other = ? RETURNING name`, other, own).Scan(&name)
		if err != nil {
			return fmt.Errorf("remove it from the other side: %w", err)
		}

		_, err = txn.ExecContext(ctx, `
			DELETE FROM connected_communities WHERE community = ? AND other = ?`, own, other)
		if err != nil {
			return fmt.Errorf("remove it from this side: %w", err)
		}

		return nil
	})
	if err != nil {
		return "", fmt.Errorf("disconnect %s from %s: %w", own, other, err)
	}

	return name, nil
}

// change runs work in one transaction.
func (s *store) change(ctx context.Context, work func(txn *sql.Tx) error) error {
	txn, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}

	err = work(txn)
	if err != nil {
		return errors.Join(err, txn.Rollback())
	}

	err = txn.Commit()
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// end ends the connections to and from a place that was deleted: a community, or
// the feed of one.
func end(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	_, err := change.ExecContext(ctx, `
		DELETE FROM connected_communities WHERE :place IN (community, other);

		DELETE FROM connection_codes WHERE :place IN (community, claimed_by);

		DELETE FROM connected_feeds WHERE :place IN (community, feed)`, sql.Named("place", place))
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
	_, err := change.ExecContext(ctx, `
		DELETE FROM connected_communities WHERE :source = :chat AND :source IN (community, other);

		DELETE FROM connection_codes WHERE :source = :chat AND :source IN (community, claimed_by);

		DELETE FROM connected_feeds WHERE :source = :chat AND community = :source`, move.Args()...)
	if err != nil {
		return fmt.Errorf("end the connections of a moved group: %w", err)
	}

	return nil
}
