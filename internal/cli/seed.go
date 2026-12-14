package cli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/totallynotdavid/botkit/internal/auth"
	"github.com/totallynotdavid/botkit/messaging"
)

func seedOwners(ctx context.Context, service *auth.Service, owners []messaging.Address, log *slog.Logger) error {
	ids := make([]string, len(owners))
	for i, owner := range owners {
		ids[i] = string(owner)
	}

	seeded, err := service.SeedOwners(ctx, ids)
	if err != nil {
		return fmt.Errorf("seed owners: %w", err)
	}

	for _, user := range seeded.Created {
		log.InfoContext(ctx, "seeded owner", "user", user)
	}

	for _, user := range seeded.Skipped {
		log.WarnContext(ctx, "owner already registered with another rank, left unchanged", "user", user)
	}

	for _, user := range seeded.Inactive {
		log.WarnContext(ctx, "owner belongs to a deactivated user, left unchanged", "user", user)
	}

	return nil
}
