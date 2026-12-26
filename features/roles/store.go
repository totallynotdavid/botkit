package roles

import (
	"context"
	"database/sql"
	_ "embed" // for the schema.
	"fmt"

	"github.com/risinghq/botkit/features/roles/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

//go:embed internal/tables/schema.sql
var schema string

// store keeps the roles each community lets its members pick.
type store struct {
	queries *tables.Queries
}

func newStore(ctx context.Context, database *sql.DB) (*store, error) {
	_, err := database.ExecContext(ctx, schema)
	if err != nil {
		return nil, fmt.Errorf("create roles table: %w", err)
	}

	return &store{queries: tables.New(database)}, nil
}

func (s *store) add(ctx context.Context, community, role messaging.Address) error {
	err := s.queries.OfferRole(ctx, tables.OfferRoleParams{Community: community, Role: role})
	if err != nil {
		return fmt.Errorf("offer role %s: %w", role, err)
	}

	return nil
}

// remove reports whether role was on the list.
func (s *store) remove(ctx context.Context, community, role messaging.Address) (bool, error) {
	removed, err := s.queries.WithdrawRole(ctx, tables.WithdrawRoleParams{Community: community, Role: role})
	if err != nil {
		return false, fmt.Errorf("withdraw role %s: %w", role, err)
	}

	return removed > 0, nil
}

func (s *store) offered(ctx context.Context, community messaging.Address) ([]messaging.Address, error) {
	roles, err := s.queries.OfferedRoles(ctx, community)
	if err != nil {
		return nil, fmt.Errorf("list offered roles: %w", err)
	}

	return roles, nil
}
