package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// createTables makes what the stores need and is not there yet. The supporters come
// before the roadmap, which refers to them.
func createTables(ctx context.Context, database *sql.DB) error {
	all := []string{
		historySchema, limitsSchema, memorySchema, checklistSchema, remindersSchema, usageSchema, shelfSchema,
		supportersSchema, roadmapSchema, githubSchema, journalSchema, summariesSchema, joiningSchema, removalsSchema,
		leaderboardSchema,
	}

	_, err := database.ExecContext(ctx, strings.Join(all, ""))
	if err != nil {
		return fmt.Errorf("create the tables: %w", err)
	}

	return nil
}
