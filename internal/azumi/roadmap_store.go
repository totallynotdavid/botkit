package azumi

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/risinghq/botkit/module"
)

// Proposer is null for what the operator added. Times are Unix seconds, and
// settled_at is 0 until the item is shipped or declined.
const roadmapSchema = `
CREATE TABLE IF NOT EXISTS azumi_roadmap (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL,
    detail TEXT NOT NULL,
    state TEXT NOT NULL,
    proposer INTEGER REFERENCES azumi_supporters (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    settled_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS azumi_votes (
    item INTEGER NOT NULL REFERENCES azumi_roadmap (id) ON DELETE CASCADE,
    supporter INTEGER NOT NULL REFERENCES azumi_supporters (id) ON DELETE CASCADE,
    PRIMARY KEY (item, supporter)
);
`

// noLimit is a LIMIT that leaves nothing out.
const noLimit = -1

// roadmapStore is the only one that reads and writes the items and their votes. It
// reads the table of supportersStore for what a vote weighs.
type roadmapStore struct{ database *sql.DB }

// wish is an item of the roadmap.
type wish struct {
	id                   int64
	title, detail, state string
	// proposer is the name of the supporter, or empty.
	proposer string
	since    time.Time
	backers  int
	points   int
}

// mostWanted lists the items in state, the most wanted first.
func (s roadmapStore) mostWanted(ctx context.Context, state string, most int) ([]*wish, error) {
	return s.query(ctx, `WHERE i.state = ?2 GROUP BY i.id ORDER BY points DESC, i.id LIMIT ?3`, state, most)
}

// lastSettled lists the items in state, the last that came there first.
func (s roadmapStore) lastSettled(ctx context.Context, state string, most int) ([]*wish, error) {
	return s.query(ctx, `WHERE i.state = ?2 GROUP BY i.id ORDER BY i.settled_at DESC, i.id DESC LIMIT ?3`, state, most)
}

// backedBy lists the open items that voter backs, the most wanted first.
func (s roadmapStore) backedBy(ctx context.Context, voter int64) ([]*wish, error) {
	return s.query(ctx, `
WHERE i.state = 'open' AND i.id IN (SELECT item FROM azumi_votes WHERE supporter = ?2)
GROUP BY i.id ORDER BY points DESC, i.id`, voter)
}

// item is nil when there is none with number.
func (s roadmapStore) item(ctx context.Context, number int64) (*wish, error) {
	found, err := s.query(ctx, `WHERE i.id = ?2 GROUP BY i.id`, number)
	if err != nil || len(found) == 0 {
		return nil, err
	}

	return found[0], nil
}

// query lists the items that which selects, whose parameters begin at ?2. A vote weighs
// as much as its supporter has given by now.
func (s roadmapStore) query(ctx context.Context, which string, args ...any) ([]*wish, error) {
	all, err := module.Read(ctx, s.database, func(rows *sql.Rows) (*wish, error) {
		var (
			one   wish
			since int64
		)

		err := rows.Scan(&one.id, &one.title, &one.detail, &one.state, &one.proposer, &since, &one.backers, &one.points)
		one.since = time.Unix(since, 0)

		return &one, err
	}, `
SELECT i.id, i.title, i.detail, i.state, coalesce(p.name, ''), i.created_at,
       count(s.id), coalesce(sum(min(s.weight, ?1)), 0) AS points
FROM azumi_roadmap i
LEFT JOIN azumi_supporters p ON p.id = i.proposer
LEFT JOIN azumi_votes v ON v.item = i.id
LEFT JOIN azumi_supporters s ON s.id = v.supporter
`+which, append([]any{maxPoints}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("read the roadmap: %w", err)
	}

	return all, nil
}

// vote reports false when voter backs most other open items already. It is one
// statement, so that two votes at once cannot both be the last allowed. Voting for the
// same item again changes nothing.
func (s roadmapStore) vote(ctx context.Context, number, voter int64, most int) (bool, error) {
	isCounted, err := module.Change(ctx, s.database, `
INSERT INTO azumi_votes (item, supporter)
SELECT ?1, ?2
WHERE (SELECT count(*) FROM azumi_votes v JOIN azumi_roadmap i ON i.id = v.item
       WHERE v.supporter = ?2 AND i.state = 'open' AND i.id != ?1) < ?3
ON CONFLICT (item, supporter) DO UPDATE SET item = excluded.item`, number, voter, most)
	if err != nil {
		return false, fmt.Errorf("count a vote: %w", err)
	}

	return isCounted, nil
}

// add keeps a new item. Its proposer is 0 for the operator.
func (s roadmapStore) add(ctx context.Context, item *wish, proposer int64) error {
	_, err := s.database.ExecContext(ctx, `
INSERT INTO azumi_roadmap (title, detail, state, proposer, created_at) VALUES (?, ?, ?, nullif(?, 0), ?)`,
		item.title, item.detail, item.state, proposer, item.since.Unix())
	if err != nil {
		return fmt.Errorf("add to the roadmap: %w", err)
	}

	return nil
}

// move brings an item to state, and reports whether it is still there. settled is in
// Unix seconds, or 0.
func (s roadmapStore) move(ctx context.Context, number, state string, settled int64) (bool, error) {
	isMoved, err := module.Change(ctx, s.database,
		`UPDATE azumi_roadmap SET state = ?, settled_at = ? WHERE id = ?`, state, settled, number)
	if err != nil {
		return false, fmt.Errorf("move an item of the roadmap: %w", err)
	}

	return isMoved, nil
}

func (s roadmapStore) remove(ctx context.Context, number string) error {
	_, err := s.database.ExecContext(ctx, `DELETE FROM azumi_roadmap WHERE id = ?`, number)
	if err != nil {
		return fmt.Errorf("delete from the roadmap: %w", err)
	}

	return nil
}
