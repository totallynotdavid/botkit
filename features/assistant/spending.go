package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	personWindow    = 24 * time.Hour
	communityWindow = 30 * 24 * time.Hour

	// directChats stands for the community in a direct chat. They share one limit,
	// or each new person would bring a limit of their own.
	directChats messaging.Address = "direct"
)

// A row is what one question cost. While the model works on it, it is an amount
// set aside, so that questions asked at once cannot pass a limit together. Times
// are Unix seconds.
const spendingSchema = `
CREATE TABLE IF NOT EXISTS assistant_spending (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    person TEXT NOT NULL,
    community TEXT NOT NULL,
    chat TEXT NOT NULL,
    micros INTEGER NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_spending_person ON assistant_spending (person, at);
CREATE INDEX IF NOT EXISTS assistant_spending_community ON assistant_spending (community, at);
`

type spending struct {
	database *sql.DB
	// person and community are the limits of each window.
	person    ai.Dollars
	community ai.Dollars
}

type used struct {
	person    ai.Dollars
	community ai.Dollars
}

// allowance is what one question may spend.
type allowance struct {
	// hold is the ID of the amount set aside, to settle.
	hold int64
	// frugal is set once half of a limit is used. A web search costs as much as
	// dozens of answers without one, so the other half is kept for those.
	frugal bool
}

// reserve sets amount aside for msg. It refuses once a limit is reached, so the
// last answer may pass it.
func (s spending) reserve(ctx context.Context, msg messaging.Message, amount ai.Dollars) (allowance, error) {
	before, err := s.used(ctx, msg)
	if err != nil {
		return allowance{}, err
	}

	allowed := allowance{frugal: 2*before.person >= s.person || 2*before.community >= s.community}

	err = s.database.QueryRowContext(ctx, `
INSERT INTO assistant_spending (person, community, chat, micros, at)
SELECT :person, :community, :chat, :hold, :now
WHERE (SELECT coalesce(sum(micros), 0) FROM assistant_spending WHERE person = :person AND at > :day) < :personal
  AND (SELECT coalesce(sum(micros), 0) FROM assistant_spending WHERE community = :community AND at > :month) < :shared
RETURNING id`,
		append(windows(msg), sql.Named("chat", msg.Chat), sql.Named("hold", amount),
			sql.Named("now", msg.Time.Unix()), sql.Named("personal", s.person), sql.Named("shared", s.community),
		)...).Scan(&allowed.hold)
	if errors.Is(err, sql.ErrNoRows) {
		return allowance{}, s.refuse(ctx, msg)
	}

	if err != nil {
		return allowance{}, fmt.Errorf("set money aside: %w", err)
	}

	return allowed, nil
}

func (s spending) refuse(ctx context.Context, msg messaging.Message) error {
	now, err := s.used(ctx, msg)
	if err != nil {
		return err
	}

	if now.person >= s.person {
		return messaging.Refuse("You have used your $%s of the last 24 hours. Ask me again later.", s.person)
	}

	if !msg.Group {
		return messaging.Refuse("Direct chats have used their $%s of the last 30 days. Ask me in a group.", s.community)
	}

	return messaging.Refuse("This community has used its $%s of the last 30 days.", s.community)
}

func (s spending) used(ctx context.Context, msg messaging.Message) (used, error) {
	var now used

	err := s.database.QueryRowContext(ctx, `
SELECT (SELECT coalesce(sum(micros), 0) FROM assistant_spending WHERE person = :person AND at > :day),
       (SELECT coalesce(sum(micros), 0) FROM assistant_spending WHERE community = :community AND at > :month)`,
		windows(msg)...).Scan(&now.person, &now.community)
	if err != nil {
		return used{}, fmt.Errorf("add up what was spent: %w", err)
	}

	return now, nil
}

// settle puts the real cost in place of what reserve set aside.
func (s spending) settle(ctx context.Context, hold int64, cost ai.Dollars) error {
	_, err := module.Change(ctx, s.database, `UPDATE assistant_spending SET micros = ? WHERE id = ?`, cost, hold)

	return err
}

func (s spending) forget(ctx context.Context, before time.Time) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM assistant_spending WHERE at < ?`, before.Unix())

	return err
}

func moveSpending(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE assistant_spending SET community = :target WHERE community = :source AND chat = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move what a chat spent: %w", err)
	}

	return nil
}

// windows names who pays for msg, and since when each limit counts.
func windows(msg messaging.Message) []any {
	community := msg.Community

	switch {
	case !msg.Group:
		community = directChats
	case community == "":
		community = msg.Chat
	}

	return []any{
		sql.Named("person", msg.User), sql.Named("community", community),
		sql.Named("day", msg.Time.Add(-personWindow).Unix()),
		sql.Named("month", msg.Time.Add(-communityWindow).Unix()),
	}
}
