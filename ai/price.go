package ai

import (
	"errors"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const (
	microPerDollar = 1_000_000
	microPerCent   = microPerDollar / 100
	searchPrice    = microPerCent

	longPrompt = 100_000
)

var errUnknownPrice = errors.New("its price is not known; use claude-haiku-5-5, claude-sonnet-5-6 or claude-opus-5-6")

// Dollars counts millionths of a dollar.
type Dollars int64

// Cents is that many cents.
func Cents(count int) Dollars { return Dollars(count) * microPerCent }

// Float is the amount in whole dollars, for a chart. Add up Dollars, which are
// exact.
func (d Dollars) Float() float64 { return float64(d) / microPerDollar }

// String shows whole cents as cents, and anything finer to a hundredth of one,
// because many answers cost less than a cent.
func (d Dollars) String() string {
	if d%microPerCent == 0 {
		return fmt.Sprintf("%.2f", d.Float())
	}

	return fmt.Sprintf("%.4f", d.Float())
}

// half is what a batch costs, rounded up.
func (d Dollars) half() Dollars { return (d + 1) / 2 } //nolint:mnd // The name says it.

// price is what a thousand tokens cost.
type price struct {
	// input is not cached. The API writes a part of it to the cache, for a quarter
	// more, and reads that part for much less in the next request.
	input, write, read Dollars
	output             Dollars
	// long multiplies all of them when a request has more than longPrompt tokens.
	long Dollars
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

// Usage is what one answer took, over all its requests.
type Usage struct {
	// Input counts every token that the model read, and Cached those of them that
	// came from the cache.
	Input, Cached, Output int64
	Searches              int64
	Cost                  Dollars
}

func (u *Usage) add(took anthropic.Usage, rates price) {
	input := took.InputTokens + took.CacheCreationInputTokens + took.CacheReadInputTokens

	tokens := Dollars(took.InputTokens)*rates.input + Dollars(took.CacheCreationInputTokens)*rates.write +
		Dollars(took.CacheReadInputTokens)*rates.read + Dollars(took.OutputTokens)*rates.output
	if input > longPrompt {
		tokens *= rates.long
	}

	u.Input += input
	u.Cached += took.CacheReadInputTokens
	u.Output += took.OutputTokens
	u.Searches += took.ServerToolUse.WebSearchRequests
	u.Cost += perThousand(tokens) + Dollars(took.ServerToolUse.WebSearchRequests)*searchPrice
}

// perThousand rounds up, so that the bot never counts less than it spent.
func perThousand(tokens Dollars) Dollars { return (tokens + 999) / 1000 } //nolint:mnd // The name says it.

// Hold is what to set aside for an answer until its cost is known: a request with
// the longest answer and every search, with the input of an ordinary question.
func (m Model) Hold() Dollars {
	const input = 10_000

	return perThousand(input*m.price.write+maxTokens*m.price.output) + maxSearches*searchPrice
}

// lost is what to count for a request that failed. The API charges nothing for
// one it answered with an error. Of any other, such as one that took too long,
// nobody learns the cost.
func (m Model) lost(err error) Dollars {
	if _, answered := errors.AsType[*anthropic.Error](err); answered {
		return 0
	}

	return m.Hold()
}
