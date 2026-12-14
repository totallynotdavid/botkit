package moderation

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/module"
)

// follow takes the warnings and audit log along. A chat that leaves a community
// takes a copy, because both have the members. Coming back does not count one
// twice.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx, `
		INSERT INTO warnings (community, member, moderator, reason, created_at)
		SELECT :target, member, moderator, reason, created_at FROM warnings AS moved
		WHERE community = :source AND NOT EXISTS (
			SELECT 1 FROM warnings AS kept
			WHERE kept.community = :target AND kept.member = moved.member AND kept.moderator = moved.moderator
				AND kept.reason = moved.reason AND kept.created_at = moved.created_at)
		ORDER BY id;

		DELETE FROM warnings WHERE community = :source AND :source = :chat;

		INSERT INTO moderation_log (community, action, outcome, member, moderator, reason, created_at)
		SELECT :target, action, outcome, member, moderator, reason, created_at FROM moderation_log AS moved
		WHERE community = :source AND NOT EXISTS (
			SELECT 1 FROM moderation_log AS kept
			WHERE kept.community = :target AND kept.action = moved.action AND kept.outcome = moved.outcome
				AND kept.member = moved.member AND kept.moderator = moved.moderator
				AND kept.reason = moved.reason AND kept.created_at = moved.created_at)
		ORDER BY id;

		DELETE FROM moderation_log WHERE community = :source AND :source = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move moderation state: %w", err)
	}

	return nil
}
