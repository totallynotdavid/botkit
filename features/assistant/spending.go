package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	personWindow    = 24 * time.Hour
	communityWindow = 30 * 24 * time.Hour

	// directChats stands for the community in a direct chat. They share one limit,
	// or each new person would bring a limit of their own.
	directChats messaging.Address = "direct"

	microPerDollar = 1_000_000
	microPerCent   = microPerDollar / 100
	searchPrice    = microPerCent

	longPrompt = 100_000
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

var errUnknownPrice = errors.New("its price is not known; use claude-haiku-5-5, claude-sonnet-5-6 or claude-opus-5-6")

// dollars counts millionths of a dollar.
type dollars int64

func cents(count int) dollars { return dollars(count) * microPerCent }

// String shows whole cents as cents, and anything finer to a hundredth of one,
// because many answers cost less than a cent.
func (d dollars) String() string {
	if d%microPerCent == 0 {
		return fmt.Sprintf("%.2f", float64(d)/microPerDollar)
	}

	return fmt.Sprintf("%.4f", float64(d)/microPerDollar)
}

// price is what a thousand tokens cost.
type price struct {
	// input is not cached. The API writes a part of it to the cache, for a quarter
	// more, and reads that part for much less in the next request.
	input, write, read dollars
	output             dollars
	// long multiplies all of them when a request has more than longPrompt tokens.
	long dollars
}

func priceOf(model string) (price, error) {
	switch model {
	case "claude-haiku-5-5":
		return price{input: 100, write: 125, read: 10, output: 500, long: 5}, nil //nolint:mnd // The case names it.
	case "claude-sonnet-5-6":
		return price{input: 2000, write: 2500, read: 100, output: 10_000, long: 1}, nil //nolint:mnd // The same.
	case "claude-opus-5-6":
		return price{input: 4000, write: 5000, read: 200, output: 20_000, long: 1}, nil //nolint:mnd // The same.
	default:
		return price{}, fmt.Errorf("%q: %w", model, errUnknownPrice)
	}
}

// usage is what one answer took, over all its requests.
type usage struct {
	// input counts every token that the model read, and cached those of them that
	// came from the cache.
	input, cached, output int64
	searches              int64
	cost                  dollars
}

func (u *usage) add(took anthropic.Usage, rates price) {
	input := took.InputTokens + took.CacheCreationInputTokens + took.CacheReadInputTokens

	tokens := dollars(took.InputTokens)*rates.input + dollars(took.CacheCreationInputTokens)*rates.write +
		dollars(took.CacheReadInputTokens)*rates.read + dollars(took.OutputTokens)*rates.output
	if input > longPrompt {
		tokens *= rates.long
	}

	u.input += input
	u.cached += took.CacheReadInputTokens
	u.output += took.OutputTokens
	u.searches += took.ServerToolUse.WebSearchRequests
	u.cost += perThousand(tokens) + dollars(took.ServerToolUse.WebSearchRequests)*searchPrice
}

// perThousand rounds up, so that the bot never counts less than it spent.
func perThousand(tokens dollars) dollars { return (tokens + 999) / 1000 } //nolint:mnd // The name says it.

// hold is what a request with the longest answer and every search costs, with
// the input of an ordinary question.
func (p price) hold() dollars {
	const input = 10_000

	return perThousand(input*p.write+maxTokens*p.output) + maxSearches*searchPrice
}

type spending struct {
	database *sql.DB
	// person and community are the limits of each window.
	person    dollars
	community dollars
}

type used struct {
	person    dollars
	community dollars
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
func (s spending) reserve(ctx context.Context, msg messaging.Message, amount dollars) (allowance, error) {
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
func (s spending) settle(ctx context.Context, hold int64, cost dollars) error {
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
