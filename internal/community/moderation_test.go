package community_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/messaging"
)

const (
	auditActionKick   = "kick"
	auditOutcomeOK    = "ok"
	auditOutcomeDeny  = "refused"
	selfModerationMsg = "yourself"
)

type auditRow struct {
	action    string
	outcome   string
	member    messaging.Address
	moderator messaging.Address
	reason    string
}

func readAuditRows(t *testing.T, database *sql.DB, community messaging.Address) []auditRow {
	t.Helper()

	rows, err := database.QueryContext(t.Context(), `
		SELECT action, outcome, member, moderator, reason
		FROM moderation_log
		WHERE community = ?
		ORDER BY id`, community)
	if err != nil {
		t.Fatalf("query moderation_log: %v", err)
	}

	defer func() {
		closeErr := rows.Close()
		if closeErr != nil {
			t.Errorf("close rows: %v", closeErr)
		}
	}()

	var out []auditRow

	for rows.Next() {
		var row auditRow

		scanErr := rows.Scan(&row.action, &row.outcome, &row.member, &row.moderator, &row.reason)
		if scanErr != nil {
			t.Fatalf("scan moderation_log: %v", scanErr)
		}

		out = append(out, row)
	}

	err = rows.Err()
	if err != nil {
		t.Fatalf("iterate moderation_log: %v", err)
	}

	return out
}

func ownerSayAt(t *testing.T, chat *room, text string, when time.Time) {
	t.Helper()

	got := chat.saysAt(t, fake.Owner, text, when)
	if got.reaction != done {
		t.Fatalf("%q got %+v, want %s", text, got, done)
	}
}

func assertRefusedSay(t *testing.T, got answer, wantReact, wantText string) {
	t.Helper()

	if got.reaction != wantReact || len(got.replies) != 1 || !strings.Contains(got.replies[0].Text, wantText) {
		t.Fatalf("got %+v, want reaction %q containing %q", got, wantReact, wantText)
	}
}

func TestKickRequiresRecentWarningAndLogsAudit(t *testing.T) {
	t.Parallel()

	database := newDatabase(t)
	server := fake.NewServer()
	chat := runWithSpeech(t, database, server, server, nil, nil, nil)
	now := time.Date(2026, time.May, 10, 12, 0, 0, 0, time.UTC)

	assertRefusedSay(t, chat.saysAt(t, fake.Owner, "!kick @luis Spam", now), failed, "Warn luis before kicking")

	// An expired warning (>24h ago) does not satisfy the default window.
	ownerSayAt(t, chat, "!warn @luis Old", now.Add(-25*time.Hour))
	assertRefusedSay(t, chat.saysAt(t, fake.Owner, "!kick @luis Spam", now), failed, "Warn luis before kicking")

	ownerSayAt(t, chat, "!warn @luis Fresh", now.Add(-time.Hour))
	ownerSayAt(t, chat, "!kick @luis Enough", now)

	if _, stayed := chat.Members()[fake.Luis]; stayed {
		t.Error("luis stayed after kick")
	}

	rows := readAuditRows(t, database, fake.Community)
	if len(rows) != 5 {
		t.Fatalf("audit rows = %+v, want 5 entries", rows)
	}

	if rows[0].action != auditActionKick || rows[0].outcome != auditOutcomeDeny {
		t.Errorf("row 0 = %+v, want refused kick", rows[0])
	}

	if rows[4].action != auditActionKick || rows[4].outcome != auditOutcomeOK || rows[4].member != fake.Luis {
		t.Errorf("row 4 = %+v, want ok kick for luis", rows[4])
	}
}

func TestDailyKickCapAndModguardSettings(t *testing.T) {
	t.Parallel()

	database := newDatabase(t)
	server := fake.NewServer()
	chat := runWithSpeech(t, database, server, server, nil, nil, nil)

	for _, user := range []messaging.Address{"u1", "u2", "u3", "u4"} {
		chat.AddMember(user)
	}

	now := time.Date(2026, time.May, 10, 12, 0, 0, 0, time.UTC)

	ownerSayAt(t, chat, "!modguard warn off", now)
	ownerSayAt(t, chat, "!kick @u1 first", now)
	ownerSayAt(t, chat, "!kick @u2 second", now.Add(time.Hour))
	assertRefusedSay(t, chat.saysAt(t, fake.Owner, "!kick @u3 third", now.Add(2*time.Hour)),
		failed, "Daily kick limit reached")

	ownerSayAt(t, chat, "!modguard cap 3", now.Add(2*time.Hour))
	ownerSayAt(t, chat, "!kick @u3 third", now.Add(2*time.Hour))
	ownerSayAt(t, chat, "!modguard cap 1", now.Add(3*time.Hour))
	ownerSayAt(t, chat, "!kick @u4 nextday", now.Add(27*time.Hour))

	status := chat.saysAt(t, fake.Owner, "!modguard", now.Add(27*time.Hour))
	assertRefusedSay(t, status, done, "Self/bot protection: always on")
}

type peerModServer struct {
	*fake.Server
}

func (*peerModServer) Authorize(_ context.Context, _, actor messaging.Address, _ messaging.Action, _ messaging.Address) error {
	if actor != fake.Owner && actor != fake.Ana {
		return messaging.Deny("You don't have permission to do that here.")
	}

	return nil
}

func TestSelfAndBotProtectionCannotBeDisabled(t *testing.T) {
	t.Parallel()

	database := newDatabase(t)
	inner := fake.NewServer()
	inner.AddMember(fake.OwnAddress)
	peer := &peerModServer{Server: inner}
	chat := runWithSpeech(t, database, inner, peer, nil, nil, nil)
	now := time.Date(2026, time.May, 10, 12, 0, 0, 0, time.UTC)

	chat.set(t, "!modguard warn off")
	chat.set(t, "!modguard cap off")

	assertRefusedSay(t, chat.saysAt(t, fake.Ana, "!kick @ana", now), refused, selfModerationMsg)
	assertRefusedSay(t, chat.saysAt(t, fake.Owner, "!kick @"+string(fake.OwnAddress), now), refused, "myself")

	rows := readAuditRows(t, database, fake.Community)
	if len(rows) != 2 || rows[0].outcome != auditOutcomeDeny || rows[1].outcome != auditOutcomeDeny {
		t.Fatalf("audit rows = %+v, want two refused entries", rows)
	}
}

func TestModerationAuditLogFollowsMovedGroup(t *testing.T) {
	t.Parallel()

	database := newDatabase(t)
	server := fake.NewServer()
	chat := runWithSpeech(t, database, server, server.Group(), nil, nil, nil)

	chat.in(t, fake.General, fake.General, "!warn @ana spam")
	chat.in(t, fake.General, parent, "!warn @ana second")

	parentRows := readAuditRows(t, database, parent)
	if len(parentRows) != 2 {
		t.Fatalf("parent audit rows = %+v, want 2 after link + new warn", parentRows)
	}

	chat.in(t, fake.General, fake.General, "!help")

	groupRows := readAuditRows(t, database, fake.General)
	if len(groupRows) != 2 {
		t.Fatalf("unlinked group audit rows = %+v, want 2 copied back", groupRows)
	}
}
