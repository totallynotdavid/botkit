package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

// limitsStore is the only one that reads and writes the calls and the quotas.
type limitsStore struct{ tables *tables.Store }

// quota is a limit that the operator gave to one person.
type quota struct {
	person    messaging.Address
	perMinute int
	note      string
}

func quotaFrom(row *tables.Quota) quota {
	return quota{person: row.Person, perMinute: row.PerMinute, note: row.Note}
}

func (s limitsStore) quotas(ctx context.Context) ([]quota, error) {
	rows, err := s.tables.Quotas(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the quotas: %w", err)
	}

	return each(rows, quotaFrom), nil
}

// quotaOf reports false for a person without one.
func (s limitsStore) quotaOf(ctx context.Context, person messaging.Address) (quota, bool, error) {
	row, err := s.tables.QuotaOf(ctx, person)
	if errors.Is(err, sql.ErrNoRows) {
		return quota{}, false, nil
	}

	if err != nil {
		return quota{}, false, fmt.Errorf("read a quota: %w", err)
	}

	return quotaFrom(&row), true, nil
}

func (s limitsStore) set(ctx context.Context, own quota, now time.Time) error {
	err := s.tables.SetQuota(ctx, tables.SetQuotaParams{
		Person: own.person, PerMinute: own.perMinute, Note: own.note, UpdatedAt: now.UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("save a quota: %w", err)
	}

	return nil
}

func (s limitsStore) unset(ctx context.Context, person messaging.Address) error {
	err := s.tables.RemoveQuota(ctx, person)
	if err != nil {
		return fmt.Errorf("drop a quota: %w", err)
	}

	return nil
}

// spend counts a call, unless person made limit of them after since already.
func (s limitsStore) spend(
	ctx context.Context, person messaging.Address, kind string, now, since time.Time, limit int,
) (bool, error) {
	isCounted, err := changed(s.tables.CountCall(ctx, tables.CountCallParams{
		Person: person, Kind: kind, At: now.UnixMilli(), Since: since.UnixMilli(), Most: int64(limit),
	}))
	if err != nil {
		return false, fmt.Errorf("count a call: %w", err)
	}

	return isCounted, nil
}

// lastButOf is when person made the call before the newest count of them, looking only
// at those after since.
func (s limitsStore) lastButOf(
	ctx context.Context, person messaging.Address, kind string, since time.Time, count int,
) (time.Time, error) {
	millis, err := s.tables.CallBefore(ctx, tables.CallBeforeParams{
		Person: person, Kind: kind, Since: since.UnixMilli(), Newest: int64(count),
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("read the calls of a person: %w", err)
	}

	return time.UnixMilli(millis), nil
}

func (s limitsStore) deleteBefore(ctx context.Context, at time.Time) error {
	err := s.tables.RemoveCallsUntil(ctx, at.UnixMilli())
	if err != nil {
		return fmt.Errorf("forget old calls: %w", err)
	}

	return nil
}
