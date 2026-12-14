package posts

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/module"
	"github.com/totallynotdavid/botkit/messaging"
)

// unplan drops the posts to a place that was deleted.
func unplan(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM posts WHERE channel = ?`, place)
	if err != nil {
		return fmt.Errorf("remove the posts to a deleted place: %w", err)
	}

	return nil
}

// follow keeps a chat's posts listed where the chat now is. The target keeps its
// own clock if it set one.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx, `
		UPDATE posts SET community = :target
		WHERE community = :source AND (:source = :chat OR channel = :chat);

		INSERT OR IGNORE INTO post_zones (community, zone)
		SELECT :target, zone FROM post_zones WHERE community = :source;

		DELETE FROM post_zones WHERE community = :source AND :source = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move posts: %w", err)
	}

	return nil
}
