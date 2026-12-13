package auth

import (
	"context"
	"errors"
	"fmt"
)

const (
	ownerRank          = "owner"
	systemRegisteredBy = "system"
)

// SeedOwnersResult reports what SeedOwners did for each requested user.
type SeedOwnersResult struct {
	// Created lists users who were unknown and were registered as owner.
	Created []string
	// Skipped lists active users with a different rank. Their rank is left
	// untouched: config never downgrades or silently overwrites a rank assigned
	// some other way.
	Skipped []string
	// Inactive lists deactivated users. Deactivation was someone's explicit
	// choice, so it is left untouched rather than reactivated or overwritten.
	Inactive []string
}

// SeedOwners makes sure every user in owners is registered with the owner rank.
// It is idempotent: running it again with the same users neither errors nor
// creates duplicates. A user with a different rank is left unchanged and
// reported in the result's Skipped field, and a deactivated one in Inactive.
func (s *Service) SeedOwners(ctx context.Context, owners []string) (*SeedOwnersResult, error) {
	result := &SeedOwnersResult{}

	for _, owner := range owners {
		user, active, err := s.repo.FindUserIgnoringActive(ctx, owner)
		if err != nil {
			if !errors.Is(err, ErrUserNotFound) {
				return nil, fmt.Errorf("failed to look up owner %q: %w", owner, err)
			}

			err = s.repo.CreateUser(ctx, owner, ownerRank, systemRegisteredBy)
			if err != nil {
				return nil, fmt.Errorf("failed to seed owner %q: %w", owner, err)
			}

			result.Created = append(result.Created, owner)

			continue
		}

		if !active {
			result.Inactive = append(result.Inactive, owner)

			continue
		}

		if user.Rank != ownerRank {
			result.Skipped = append(result.Skipped, owner)
		}
	}

	return result, nil
}
