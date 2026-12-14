package tasks

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/totallynotdavid/botkit/internal/module"
)

// follow keeps the tasks given in a chat, and its leave to receive them over
// HTTP, where the chat now is.
func follow(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx, `
		UPDATE tasks SET community = :target
		WHERE community = :source AND (:source = :chat OR channel = :chat);

		UPDATE task_channels SET community = :target
		WHERE community = :source AND (:source = :chat OR channel = :chat)`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move tasks: %w", err)
	}

	return nil
}
