package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/messaging"
)

// Times are Unix seconds. The accounts of one person share the random value of
// person. An account has at most one code, which claimed_by, the account that
// wrote it to the bot, still has to confirm.
const schema = `
CREATE TABLE IF NOT EXISTS linked_accounts (
    address TEXT PRIMARY KEY,
    person TEXT NOT NULL,
    chat TEXT NOT NULL,
    name TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_linked_accounts ON linked_accounts(person);

CREATE TABLE IF NOT EXISTS link_codes (
    address TEXT PRIMARY KEY,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    code TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    claimed_by TEXT
);
`

// account is one person's account on one service.
type account struct {
	address messaging.Address
	// chat is the direct chat of the account with the bot.
	chat messaging.Address
	// name is the messaging.Message Account.
	name string
}

// store keeps which accounts belong to the same person.
type store struct {
	db *sql.DB
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create identity tables: %w", err)
	}

	return &store{db: database}, nil
}

// issue replaces the code of owner.
func (s *store) issue(ctx context.Context, owner account, code string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO link_codes (address, chat, name, code, expires_at) VALUES (?, ?, ?, ?, ?)`,
		owner.address, owner.chat, owner.name, code, expires.Unix())
	if err != nil {
		return fmt.Errorf("save link code of %s: %w", owner.address, err)
	}

	return nil
}

// claim records that claimant wrote code, in place of any other it wrote, and
// returns the account that asked for the code. The result is nil when the code
// is not valid at now. Claiming one's own code leaves nothing to confirm.
func (s *store) claim(ctx context.Context, claimant messaging.Address, code string, now time.Time) (*account, error) {
	var owner *account

	err := s.change(ctx, func(txn *sql.Tx) error {
		_, err := txn.ExecContext(ctx, `UPDATE link_codes SET claimed_by = NULL WHERE claimed_by = ?`, claimant)
		if err != nil {
			return fmt.Errorf("drop earlier claims: %w", err)
		}

		owner, err = readAccount(txn.QueryRowContext(ctx, `
			UPDATE link_codes SET claimed_by = NULLIF(?, address) WHERE code = ? AND expires_at > ?
			RETURNING address, chat, name`, claimant, code, now.Unix()))

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("claim link code for %s: %w", claimant, err)
	}

	return owner, nil
}

// confirm links claimant to the account whose code it claimed, spends the code
// and returns that account. The accounts already linked to either of them
// become one person's. The result is nil when there is no valid claim at now.
func (s *store) confirm(ctx context.Context, claimant account, now time.Time) (*account, error) {
	var owner *account

	err := s.change(ctx, func(txn *sql.Tx) error {
		var err error

		owner, err = readAccount(txn.QueryRowContext(ctx, `
			DELETE FROM link_codes WHERE claimed_by = ? AND expires_at > ?
			RETURNING address, chat, name`, claimant.address, now.Unix()))
		if err != nil || owner == nil {
			return err
		}

		return link(ctx, txn, *owner, claimant)
	})
	if err != nil {
		return nil, fmt.Errorf("confirm link of %s: %w", claimant.address, err)
	}

	return owner, nil
}

func link(ctx context.Context, txn *sql.Tx, owner, claimant account) error {
	person := rand.Text()

	err := txn.QueryRowContext(ctx, `SELECT person FROM linked_accounts WHERE address = ?`, owner.address).Scan(&person)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find the person: %w", err)
	}

	_, err = txn.ExecContext(ctx, `
		UPDATE linked_accounts SET person = ?
		WHERE person = (SELECT person FROM linked_accounts WHERE address = ?)`, person, claimant.address)
	if err != nil {
		return fmt.Errorf("join two persons: %w", err)
	}

	for _, each := range []account{owner, claimant} {
		_, err = txn.ExecContext(ctx, `
			INSERT INTO linked_accounts (address, person, chat, name) VALUES (?, ?, ?, ?)
			ON CONFLICT(address) DO UPDATE SET chat = excluded.chat, name = excluded.name`,
			each.address, person, each.chat, each.name)
		if err != nil {
			return fmt.Errorf("save account %s: %w", each.address, err)
		}
	}

	return nil
}

// accounts returns every account of the person address belongs to, in the order
// they were linked, or none when address is linked to nothing.
func (s *store) accounts(ctx context.Context, address messaging.Address) (linked []account, err error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT address, chat, name FROM linked_accounts
		WHERE person = (SELECT person FROM linked_accounts WHERE address = ?) ORDER BY rowid`, address)
	if err != nil {
		return nil, fmt.Errorf("list accounts of %s: %w", address, err)
	}

	defer func() { err = errors.Join(err, rows.Close()) }()

	for rows.Next() {
		var each account

		err = rows.Scan(&each.address, &each.chat, &each.name)
		if err != nil {
			return nil, fmt.Errorf("read account of %s: %w", address, err)
		}

		linked = append(linked, each)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("list accounts of %s: %w", address, err)
	}

	return linked, nil
}

// unlink takes address away from its person. A single account left behind is
// linked to nothing, so it goes too.
func (s *store) unlink(ctx context.Context, address messaging.Address) error {
	err := s.change(ctx, func(txn *sql.Tx) error {
		var person string

		err := txn.QueryRowContext(ctx, `DELETE FROM linked_accounts WHERE address = ? RETURNING person`, address).Scan(&person)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("remove account: %w", err)
		}

		_, err = txn.ExecContext(ctx, `
			DELETE FROM linked_accounts
			WHERE person = ? AND (SELECT COUNT(*) FROM linked_accounts WHERE person = ?) = 1`, person, person)
		if err != nil {
			return fmt.Errorf("remove the last account: %w", err)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("unlink %s: %w", address, err)
	}

	return nil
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

// readAccount returns the account in row, or nil when there is no row.
func readAccount(row *sql.Row) (*account, error) {
	var found account

	err := row.Scan(&found.address, &found.chat, &found.name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // every caller reads nil as "no such account".
	}

	if err != nil {
		return nil, fmt.Errorf("read account: %w", err)
	}

	return &found, nil
}
