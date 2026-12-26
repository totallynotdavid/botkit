package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/features/assistant/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

const (
	personWindow    = 24 * time.Hour
	communityWindow = 30 * 24 * time.Hour

	// directChats stands for the community in a direct chat. They share one limit,
	// or each new person would bring a limit of their own.
	directChats messaging.Address = "direct"
)

type spending struct {
	store *tables.Store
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

	hold, err := s.store.Reserve(ctx, tables.ReserveParams{
		Person: msg.User, Community: payerOf(msg), Chat: msg.Chat, Micros: amount, At: msg.Time.Unix(),
		Day: msg.Time.Add(-personWindow).Unix(), PersonLimit: int64(s.person),
		Month: msg.Time.Add(-communityWindow).Unix(), CommunityLimit: int64(s.community),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return allowance{}, s.refuse(ctx, msg)
	}

	if err != nil {
		return allowance{}, fmt.Errorf("set money aside: %w", err)
	}

	return allowance{hold: hold, frugal: 2*before.person >= s.person || 2*before.community >= s.community}, nil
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
	person, err := s.store.SpentByPerson(ctx, tables.SpentByPersonParams{
		Person: msg.User, At: msg.Time.Add(-personWindow).Unix(),
	})
	if err != nil {
		return used{}, fmt.Errorf("add up what a person spent: %w", err)
	}

	community, err := s.store.SpentByCommunity(ctx, tables.SpentByCommunityParams{
		Community: payerOf(msg), At: msg.Time.Add(-communityWindow).Unix(),
	})
	if err != nil {
		return used{}, fmt.Errorf("add up what a community spent: %w", err)
	}

	return used{person: ai.Dollars(person), community: ai.Dollars(community)}, nil
}

// settle puts the real cost in place of what reserve set aside.
func (s spending) settle(ctx context.Context, hold int64, cost ai.Dollars) error {
	return s.store.Settle(ctx, tables.SettleParams{Micros: cost, ID: hold})
}

// payerOf is the community whose limit msg counts for.
func payerOf(msg messaging.Message) messaging.Address {
	switch {
	case !msg.Group:
		return directChats
	case msg.Community == "":
		return msg.Chat
	default:
		return msg.Community
	}
}
