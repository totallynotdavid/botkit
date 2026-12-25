package yunta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	supportersFeature = "supporters"

	viaCoffee = "Buy Me a Coffee"

	// supportersPerMinute is how many answers they get without a setting.
	supportersPerMinute = 5

	// maxPoints is the most that one vote weighs, so that nobody can buy the roadmap.
	maxPoints = 5
)

// Payment tells the payments of Buy Me a Coffee apart, and is null for a supporter
// that the operator added. Times are Unix seconds.
const supportersSchema = `
CREATE TABLE IF NOT EXISTS yunta_supporters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    via TEXT NOT NULL,
    coffees INTEGER NOT NULL,
    note TEXT NOT NULL,
    since INTEGER NOT NULL,
    payment TEXT UNIQUE
);
CREATE TABLE IF NOT EXISTS yunta_identities (
    identity TEXT PRIMARY KEY,
    supporter INTEGER NOT NULL REFERENCES yunta_supporters (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS yunta_identities_supporter ON yunta_identities (supporter);
`

const supportersGuide = `The people who chipped in to run you:
- When someone asks who supports you or who pays for you, look the list up. It has no amounts, so never give or guess one.
- Never ask for money, and never bring it up yourself. Nobody has to give anything.
- `

// supporters are the people who helped to pay for the bot or to build it.
type supporters struct {
	database *sql.DB
	// chipIn is what the operator says to someone who wants to help, or empty.
	chipIn string
}

type supporter struct {
	id        int64
	name, via string
	// identities are who the supporter is in the chats, separated by commas.
	identities string
	// coffees is how much they gave, in coffees and never in money.
	coffees int
	note    string
	since   time.Time
}

func (s supporters) module(paid *coffee) module.Module {
	return module.Module{
		Name: supportersFeature, About: "Says who has chipped in to run it, and never how much.",
		Guide: s.guide(), Page: s.page(paid), Hooks: paid.hooks(),
		Tools: []module.Tool{{
			Name:        "list_supporters",
			Description: "Look up who has chipped in to run you, and how each of them helped.",
			Place:       module.InBoth, Unasked: true,
			Run: module.Takes(func(ctx context.Context, _ module.Request, _ struct{}) (string, error) {
				return s.told(ctx)
			}),
		}},
	}
}

func (s supporters) guide() string {
	if s.chipIn == "" {
		return supportersGuide + "When someone wants to help, point them at your code. Your operator has set up no way to give money."
	}

	return supportersGuide + "When someone wants to help, pass on what your operator says about it: " + s.chipIn
}

// told is the list for the model, which passes it on to anyone.
func (s supporters) told(ctx context.Context) (string, error) {
	all, err := s.list(ctx)
	if err != nil {
		return "", err
	}

	if len(all) == 0 {
		return "Nobody yet.", nil
	}

	lines := make([]string, 0, len(all))

	for _, one := range all {
		line := "- " + one.name + ", " + one.via
		if one.note != "" {
			line += ": " + one.note
		}

		lines = append(lines, line)
	}

	return strings.Join(lines, "\n"), nil
}

// list has the latest supporter first.
func (s supporters) list(ctx context.Context) ([]*supporter, error) {
	all, err := module.Read(ctx, s.database, func(rows *sql.Rows) (*supporter, error) {
		var (
			one   supporter
			since int64
		)

		err := rows.Scan(&one.id, &one.name, &one.via, &one.coffees, &one.note, &since, &one.identities)
		one.since = time.Unix(since, 0)

		return &one, err
	}, `
SELECT id, name, via, coffees, note, since,
       coalesce((SELECT group_concat(identity, ', ' ORDER BY identity) FROM yunta_identities WHERE supporter = id), '')
FROM yunta_supporters ORDER BY since DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list the supporters: %w", err)
	}

	return all, nil
}

// find returns the number of the supporter that person is, or 0.
func (s supporters) find(ctx context.Context, person messaging.Address) (int64, error) {
	var found int64

	err := s.database.QueryRowContext(ctx,
		`SELECT supporter FROM yunta_identities WHERE identity = ?`, identityOf(string(person))).Scan(&found)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("look a supporter up: %w", err)
	}

	return found, nil
}

// identities are all that belong to supporters.
func (s supporters) identities(ctx context.Context) (map[string]bool, error) {
	all, err := module.Read(ctx, s.database, func(rows *sql.Rows) (string, error) {
		var one string

		err := rows.Scan(&one)

		return one, err
	}, `SELECT identity FROM yunta_identities`)
	if err != nil {
		return nil, fmt.Errorf("list who the supporters are: %w", err)
	}

	known := make(map[string]bool, len(all))
	for _, one := range all {
		known[one] = true
	}

	return known, nil
}

func (s supporters) create(ctx context.Context, own *supporter) error {
	return s.save(ctx, own, `
INSERT INTO yunta_supporters (name, via, coffees, note, since) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		own.name, own.via, own.coffees, own.note, own.since.Unix())
}

// change keeps how and since when the supporter helped.
func (s supporters) change(ctx context.Context, number string, own *supporter) error {
	return s.save(ctx, own, `
UPDATE yunta_supporters SET name = ?, coffees = ?, note = ? WHERE id = ? RETURNING id`,
		own.name, own.coffees, own.note, number)
}

// save runs query, which returns the number of the supporter, and ties the
// identities to it.
func (s supporters) save(ctx context.Context, own *supporter, query string, args ...any) error {
	change, err := s.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("start to save a supporter: %w", err)
	}
	defer change.Rollback() //nolint:errcheck // it does nothing after the commit.

	err = change.QueryRowContext(ctx, query, args...).Scan(&own.id)
	if errors.Is(err, sql.ErrNoRows) {
		return messaging.Refuse("This supporter is not in the list any more.")
	}

	if err != nil {
		return fmt.Errorf("save a supporter: %w", err)
	}

	err = own.tie(ctx, change)
	if err != nil {
		return err
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("finish saving a supporter: %w", err)
	}

	return nil
}

// tie makes the identities of the supporter exactly those that it has now. One that
// belonged to someone else moves here.
func (s *supporter) tie(ctx context.Context, change *sql.Tx) error {
	_, err := change.ExecContext(ctx, `DELETE FROM yunta_identities WHERE supporter = ?`, s.id)
	if err != nil {
		return fmt.Errorf("untie a supporter: %w", err)
	}

	for _, one := range strings.FieldsFunc(s.identities, isBetweenIdentities) {
		own := identityOf(one)
		if own == "" {
			continue
		}

		_, err = change.ExecContext(ctx, `INSERT OR REPLACE INTO yunta_identities (identity, supporter) VALUES (?, ?)`, own, s.id)
		if err != nil {
			return fmt.Errorf("tie a supporter: %w", err)
		}
	}

	return nil
}

func (s supporters) remove(ctx context.Context, number string) error {
	_, err := s.database.ExecContext(ctx, `DELETE FROM yunta_supporters WHERE id = ?`, number)
	if err != nil {
		return fmt.Errorf("remove a supporter: %w", err)
	}

	return nil
}

// isBetweenIdentities leaves spaces alone, because people write phone numbers with
// them.
func isBetweenIdentities(letter rune) bool { return strings.ContainsRune(",;\n", letter) }

var phoneNumber = regexp.MustCompile(`^\+?\d[\d\s().-]{5,}$`)

// identityOf brings an address of a service, and a number or a name as the operator
// types it, to one form.
func identityOf(text string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(text), "@"), "@")
	// WhatsApp adds the device to some addresses.
	name, _, _ = strings.Cut(name, ":")
	name = strings.TrimSpace(name)

	if !phoneNumber.MatchString(name) {
		return strings.ToLower(name)
	}

	return strings.Map(func(letter rune) rune {
		if unicode.IsDigit(letter) {
			return letter
		}

		return -1
	}, name)
}
