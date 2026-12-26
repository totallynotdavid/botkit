package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/features/identity/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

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
	database *sql.DB
	queries  *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create identity tables: %w", err)
	}

	return &store{database: database, queries: tables.New(database)}, nil
}

// issue replaces the code of owner.
func (s *store) issue(ctx context.Context, owner account, code string, expires time.Time) error {
	err := s.queries.IssueCode(ctx, tables.IssueCodeParams{
		Address: owner.address, Chat: owner.chat, Name: owner.name, Code: code, ExpiresAt: expires.Unix(),
	})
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

	err := module.Together(ctx, s.database, func(change *sql.Tx) error {
		queries := tables.New(change)

		err := queries.DropClaimsOf(ctx, string(claimant))
		if err != nil {
			return fmt.Errorf("drop earlier claims: %w", err)
		}

		row, err := queries.ClaimCode(ctx, tables.ClaimCodeParams{
			Claimant: string(claimant), Code: code, Now: now.Unix(),
		})
		owner, err = found(tables.AccountsWithRow(row), err)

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

	err := module.Together(ctx, s.database, func(change *sql.Tx) error {
		queries := tables.New(change)

		row, err := queries.SpendClaimedCode(ctx, tables.SpendClaimedCodeParams{
			Claimant: string(claimant.address), Now: now.Unix(),
		})

		owner, err = found(tables.AccountsWithRow(row), err)
		if err != nil || owner == nil {
			return err
		}

		return link(ctx, queries, *owner, claimant)
	})
	if err != nil {
		return nil, fmt.Errorf("confirm link of %s: %w", claimant.address, err)
	}

	return owner, nil
}

func link(ctx context.Context, queries *tables.Queries, owner, claimant account) error {
	person, err := queries.PersonOf(ctx, owner.address)
	if errors.Is(err, sql.ErrNoRows) {
		person, err = rand.Text(), nil
	}

	if err != nil {
		return fmt.Errorf("find the person: %w", err)
	}

	err = queries.JoinPersons(ctx, tables.JoinPersonsParams{Person: person, Address: claimant.address})
	if err != nil {
		return fmt.Errorf("join two persons: %w", err)
	}

	for _, each := range []account{owner, claimant} {
		err = queries.SaveAccount(ctx, tables.SaveAccountParams{
			Address: each.address, Person: person, Chat: each.chat, Name: each.name,
		})
		if err != nil {
			return fmt.Errorf("save account %s: %w", each.address, err)
		}
	}

	return nil
}

// accounts returns every account of the person address belongs to, in the order
// they were linked, or none when address is linked to nothing.
func (s *store) accounts(ctx context.Context, address messaging.Address) ([]account, error) {
	rows, err := s.queries.AccountsWith(ctx, address)
	if err != nil {
		return nil, fmt.Errorf("list accounts of %s: %w", address, err)
	}

	linked := make([]account, 0, len(rows))
	for _, row := range rows {
		linked = append(linked, account{address: row.Address, chat: row.Chat, name: row.Name})
	}

	return linked, nil
}

// unlink takes address away from its person. A single account left behind is
// linked to nothing, so it goes too.
func (s *store) unlink(ctx context.Context, address messaging.Address) error {
	err := module.Together(ctx, s.database, func(change *sql.Tx) error {
		queries := tables.New(change)

		person, err := queries.RemoveAccount(ctx, address)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("remove account: %w", err)
		}

		err = queries.RemoveLastAccount(ctx, person)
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

// found returns the account in row, or nil when the query found no row.
func found(row tables.AccountsWithRow, err error) (*account, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // every caller reads nil as "no such account".
	}

	if err != nil {
		return nil, fmt.Errorf("read account: %w", err)
	}

	return &account{address: row.Address, chat: row.Chat, name: row.Name}, nil
}
