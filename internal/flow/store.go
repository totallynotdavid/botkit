package flow

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/risinghq/botkit/internal/flow/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

//go:embed internal/tables/schema.sql
var schema string

// FollowUp is a claimed reminder for a user who explicitly opted in.
type FollowUp struct {
	User       messaging.Address
	LastChoice string
	ClaimedAt  time.Time
}

// Store keeps every user's State and conversation history in the shared
// SQLite database. It is the only writer of both tables. Inbound turns use
// Turn; the follow-up scheduler uses state-only claims/releases and a
// history-only append.
//
// requires_human_agent has one writer in each direction. A turn can set it,
// by leaving State.RequiresHumanAgent true when it began false, and only
// ClearHandoff clears it. ClearHandoff may run in another process, outside the
// per-user lock, so no save may write the flag back as false or restore a value
// it loaded: a save writes the flag only to raise it.
type Store struct {
	db      *sql.DB
	queries *tables.Queries

	mu sync.Mutex
	// locks holds a lock for each user with a turn running or waiting, and no
	// other, so it does not grow with the number of users the bot has met.
	locks map[messaging.Address]*userLock
}

// userLock serializes the turns of one user. It is a channel rather than a
// sync.Mutex so that waiting for it can be cancelled.
type userLock struct {
	held chan struct{}
	// turns counts the turns holding or waiting for this lock. Store.mu guards it.
	turns int
}

// NewStore creates the store's tables if they do not exist.
func NewStore(ctx context.Context, database *sql.DB) (*Store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("exec schema: %w", err)
	}

	return &Store{db: database, queries: tables.New(database), locks: make(map[messaging.Address]*userLock)}, nil
}

// Turn runs one turn of user's conversation: it loads their state, or a new
// one for a user with none, and calls turn with it. When turn succeeds, Turn
// saves the state turn left and the messages it returned in one transaction,
// and sets LastUpdated to the current time in UTC. When turn or the save
// fails, nothing is stored, and the error is returned.
//
// Turns of one user run one at a time, in the order they get the lock. Replies
// sent after Turn returns are not ordered, because the lock is already
// released. Turns of different users run in parallel. The lock is in this
// process: two processes running the bot on one database are not supported.
// turn must not start a turn of the same user.
//
// A turn raises RequiresHumanAgent by setting it. It cannot lower it. A
// State.RequiresHumanAgent that was true when turn began is not saved again,
// so a ClearHandoff that lands during the turn holds.
func (s *Store) Turn(ctx context.Context, user messaging.Address, turn func(state *State) ([]StoredMessage, error)) error {
	lock, err := s.acquire(ctx, user)
	if err != nil {
		return err
	}

	defer s.release(user, lock)

	state, err := s.load(ctx, user)
	if err != nil {
		return err
	}

	waiting := state.RequiresHumanAgent

	messages, err := turn(state)
	if err != nil {
		return fmt.Errorf("turn of %s: %w", user, err)
	}

	return s.saveInbound(ctx, user, state, messages, state.RequiresHumanAgent && !waiting)
}

// Handoff is a user the flow handed to a person: the flow set
// RequiresHumanAgent and nobody has cleared it.
type Handoff struct {
	User messaging.Address
	// Name is the name the user gave or their profile name, or empty.
	Name string
	// Node is where the conversation stands.
	Node string
	// Since is when the user last wrote.
	Since time.Time
	// LastMessage is the start of what the user last wrote, or empty.
	LastMessage string
}

// ErrNoHandoff is returned by ClearHandoff for a user who is not waiting for a
// person.
var ErrNoHandoff = errors.New("no hand-off for this user")

// Handoffs lists the users waiting for a person, the longest wait first.
func (s *Store) Handoffs(ctx context.Context) ([]Handoff, error) {
	waiting, err := s.queries.WaitingForAPerson(ctx)
	if err != nil {
		return nil, fmt.Errorf("list hand-offs: %w", err)
	}

	handoffs := make([]Handoff, 0, len(waiting))

	for _, one := range waiting {
		hint, err := s.historyHint(ctx, one.UserID)
		if err != nil {
			return nil, err
		}

		handoffs = append(handoffs, Handoff{
			User: one.UserID, Name: one.UserName, Node: one.CurrentNode, Since: one.LastUpdated, LastMessage: hint,
		})
	}

	return handoffs, nil
}

// ClearHandoff records that a person has taken over user, so the user leaves
// Handoffs. It changes nothing else, LastUpdated included, and is one
// statement, so it is safe beside a running bot, even from another process: a
// turn in flight cannot write the flag back. Only a later escalation by the
// flow sets it again. It returns ErrNoHandoff for a user who is not waiting.
func (s *Store) ClearHandoff(ctx context.Context, user messaging.Address) error {
	changed, err := s.queries.ClearHandoff(ctx, user)
	if err != nil {
		return fmt.Errorf("clear hand-off of %s: %w", user, err)
	}

	if changed == 0 {
		return fmt.Errorf("%w: %s", ErrNoHandoff, user)
	}

	return nil
}

// MessageCount returns how many messages, sent and received, user's history
// holds.
func (s *Store) MessageCount(ctx context.Context, user messaging.Address) (int, error) {
	count, err := s.queries.CountMessages(ctx, user)
	if err != nil {
		return 0, fmt.Errorf("count messages of %s: %w", user, err)
	}

	return int(count), nil
}

// ClaimFollowUps atomically claims reminders that are both opted in and past
// the interval. A claim is released when its send fails; a successful send
// leaves the claim as the user's last-follow-up timestamp. The write preserves
// LastUpdated, which belongs to inbound conversation activity.
func (s *Store) ClaimFollowUps(ctx context.Context, now time.Time, interval time.Duration) ([]FollowUp, error) {
	now = now.UTC()
	cutoff := now.Add(-interval)

	users, err := s.queries.UsersToFollowUp(ctx, sql.NullTime{Time: cutoff, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("find follow-ups: %w", err)
	}

	claimed := make([]FollowUp, 0, len(users))
	for _, user := range users {
		followUp, err := s.claimFollowUp(ctx, user, cutoff, now)
		if err != nil {
			releaseErr := s.releaseClaims(claimed, ctx)

			return nil, errors.Join(err, releaseErr)
		}

		if followUp != nil {
			claimed = append(claimed, *followUp)
		}
	}

	return claimed, nil
}

// ReleaseFollowUp returns a failed claim to the eligible pool. It only clears
// the matching timestamp, so a newer successful scheduler cannot be undone.
func (s *Store) ReleaseFollowUp(ctx context.Context, user messaging.Address, claimedAt time.Time) error {
	return s.schedulerState(ctx, user, func(state *State) error {
		if state.LastFollowUp.Equal(claimedAt) {
			state.LastFollowUp = time.Time{}
		}

		return nil
	})
}

// RecordFollowUp appends a bot-initiated reminder after its send succeeds. It
// writes history only: the claim already records the send attempt and remains
// in place even if this history write fails, preventing a duplicate reminder.
func (s *Store) RecordFollowUp(ctx context.Context, user messaging.Address, timestamp time.Time, text string) error {
	lock, err := s.acquire(ctx, user)
	if err != nil {
		return err
	}
	defer s.release(user, lock)

	state, err := s.load(ctx, user)
	if err != nil {
		return err
	}

	err = addMessage(ctx, s.queries, user, StoredMessage{
		Timestamp: timestamp.UTC(), Direction: Outbound, Content: text, NodeID: state.CurrentNode,
	})
	if err != nil {
		return fmt.Errorf("save follow-up history of %s: %w", user, err)
	}

	return nil
}

// acquire takes user's lock, waiting for the turn that holds it. It gives up
// when ctx is done.
func (s *Store) acquire(ctx context.Context, user messaging.Address) (*userLock, error) {
	s.mu.Lock()

	lock := s.locks[user]
	if lock == nil {
		lock = &userLock{held: make(chan struct{}, 1)}
		s.locks[user] = lock
	}

	lock.turns++

	s.mu.Unlock()

	select {
	case lock.held <- struct{}{}:
		return lock, nil
	case <-ctx.Done():
		s.forget(user, lock)

		return nil, fmt.Errorf("wait for turn of %s: %w", user, context.Cause(ctx))
	}
}

func (s *Store) release(user messaging.Address, lock *userLock) {
	<-lock.held

	s.forget(user, lock)
}

// forget ends one turn's interest in lock and drops it when no turn is left.
func (s *Store) forget(user messaging.Address, lock *userLock) {
	s.mu.Lock()
	defer s.mu.Unlock()

	lock.turns--
	if lock.turns == 0 {
		delete(s.locks, user)
	}
}

// load returns the state of user. A user with none stored yet is new, not an
// error: they get an empty State.
func (s *Store) load(ctx context.Context, user messaging.Address) (*State, error) {
	kept, err := s.queries.StateOf(ctx, user)
	if errors.Is(err, sql.ErrNoRows) {
		return &State{UserID: user}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("load state of %s: %w", user, err)
	}

	return &State{
		UserID:             kept.UserID,
		CurrentNode:        kept.CurrentNode,
		UserName:           kept.UserName,
		CourseInterest:     kept.CourseInterest,
		SelectedCourseID:   kept.SelectedCourseID,
		LastChoice:         kept.LastChoice,
		FollowUpOptIn:      kept.FollowUpOptIn,
		LastFollowUp:       kept.LastFollowUp.Time,
		ConsultedPrice:     kept.ConsultedPrice,
		VoucherPath:        kept.VoucherPath,
		RequiresHumanAgent: kept.RequiresHumanAgent,
		LastUpdated:        kept.LastUpdated,
	}, nil
}

// historyHint returns the most recent non-empty inbound text, bounded so an
// old message cannot turn a short reply into an accidental transcript dump.
func (s *Store) historyHint(ctx context.Context, user messaging.Address) (string, error) {
	text, err := s.queries.LastWords(ctx, user)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("load history hint of %s: %w", user, err)
	}

	const maxHint = 80
	if len([]rune(text)) > maxHint {
		text = string([]rune(text)[:maxHint]) + "…"
	}

	return text, nil
}

func (s *Store) claimFollowUp(ctx context.Context, user messaging.Address, cutoff, claimedAt time.Time) (*FollowUp, error) {
	var followUp *FollowUp

	err := s.schedulerState(ctx, user, func(state *State) error {
		if !state.FollowUpOptIn || (!state.LastFollowUp.IsZero() && state.LastFollowUp.After(cutoff)) {
			return nil
		}

		state.LastFollowUp = claimedAt
		followUp = &FollowUp{User: user, LastChoice: state.LastChoice, ClaimedAt: claimedAt}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return followUp, nil
}

// schedulerState changes only scheduler-owned state and preserves LastUpdated.
// The app separately treats a recent claim as activity without rewriting the
// inbound conversation clock.
func (s *Store) schedulerState(ctx context.Context, user messaging.Address, change func(*State) error) error {
	lock, err := s.acquire(ctx, user)
	if err != nil {
		return err
	}
	defer s.release(user, lock)

	state, err := s.load(ctx, user)
	if err != nil {
		return err
	}

	err = change(state)
	if err != nil {
		return err
	}

	return s.saveScheduler(ctx, user, state)
}

func (s *Store) releaseClaims(claimed []FollowUp, ctx context.Context) error {
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()

	var errs []error

	for _, followUp := range claimed {
		err := s.ReleaseFollowUp(releaseCtx, followUp.User, followUp.ClaimedAt)
		if err != nil {
			errs = append(errs, fmt.Errorf("release follow-up for %s: %w", followUp.User, err))
		}
	}

	return errors.Join(errs...)
}

// saveInbound commits an inbound turn and its history atomically. It updates
// LastUpdated only after the transaction succeeds. escalated is whether the
// turn raised RequiresHumanAgent. Only then is the flag written.
func (s *Store) saveInbound(ctx context.Context, user messaging.Address, state *State, messages []StoredMessage, escalated bool) error {
	saved := *state
	saved.LastUpdated = time.Now().UTC()
	saved.RequiresHumanAgent = escalated

	err := s.save(ctx, user, &saved, messages)
	if err != nil {
		return err
	}

	state.LastUpdated = saved.LastUpdated

	return nil
}

// saveScheduler commits scheduler-owned state without changing LastUpdated or
// RequiresHumanAgent.
func (s *Store) saveScheduler(ctx context.Context, user messaging.Address, state *State) error {
	saved := *state
	saved.RequiresHumanAgent = false

	return s.save(ctx, user, &saved, nil)
}

// save stores state and messages in one transaction: either all of them are
// stored or none is. A true state.RequiresHumanAgent raises the stored flag. A
// false one leaves it as it is.
func (s *Store) save(ctx context.Context, user messaging.Address, state *State, messages []StoredMessage) error {
	err := module.Together(ctx, s.db, func(change *sql.Tx) error {
		return saveTurn(ctx, s.queries.WithTx(change), user, state, messages)
	})
	if err != nil {
		return fmt.Errorf("save state of %s: %w", user, err)
	}

	return nil
}

func saveTurn(
	ctx context.Context, queries *tables.Queries, user messaging.Address, state *State, messages []StoredMessage,
) error {
	err := queries.SaveState(ctx, tables.SaveStateParams{
		UserID:             user,
		CurrentNode:        state.CurrentNode,
		UserName:           state.UserName,
		CourseInterest:     state.CourseInterest,
		SelectedCourseID:   state.SelectedCourseID,
		LastChoice:         state.LastChoice,
		FollowUpOptIn:      state.FollowUpOptIn,
		LastFollowUp:       sql.NullTime{Time: state.LastFollowUp.UTC(), Valid: !state.LastFollowUp.IsZero()},
		ConsultedPrice:     state.ConsultedPrice,
		VoucherPath:        state.VoucherPath,
		RequiresHumanAgent: state.RequiresHumanAgent,
		LastUpdated:        state.LastUpdated,
	})
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}

	for _, message := range messages {
		err = addMessage(ctx, queries, user, message)
		if err != nil {
			return err
		}
	}

	return nil
}

func addMessage(ctx context.Context, queries *tables.Queries, user messaging.Address, message StoredMessage) error {
	err := queries.AddMessage(ctx, tables.AddMessageParams{
		UserID:         user,
		Timestamp:      message.Timestamp,
		Direction:      string(message.Direction),
		MessageContent: message.Content,
		NodeID:         message.NodeID,
	})
	if err != nil {
		return fmt.Errorf("%s message: %w", message.Direction, err)
	}

	return nil
}
