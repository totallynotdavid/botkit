package module_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/risinghq/botkit"
	"github.com/risinghq/botkit/botkittest"
	"github.com/risinghq/botkit/discord"
	"github.com/risinghq/botkit/features/assistant"
	"github.com/risinghq/botkit/features/connect"
	"github.com/risinghq/botkit/features/events"
	"github.com/risinghq/botkit/features/identity"
	"github.com/risinghq/botkit/features/lighthouse"
	"github.com/risinghq/botkit/features/moderation"
	"github.com/risinghq/botkit/features/notion"
	"github.com/risinghq/botkit/features/places"
	"github.com/risinghq/botkit/features/posts"
	"github.com/risinghq/botkit/features/roles"
	"github.com/risinghq/botkit/features/sheets"
	"github.com/risinghq/botkit/features/spam"
	"github.com/risinghq/botkit/features/stickers"
	"github.com/risinghq/botkit/features/tasks"
	"github.com/risinghq/botkit/features/tickets"
	"github.com/risinghq/botkit/features/tone"
	"github.com/risinghq/botkit/internal/azumi"
	"github.com/risinghq/botkit/internal/bot/fake"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// staysAfterDeletion has the columns that still name a chat that is gone, and why.
func staysAfterDeletion() map[column]string {
	return map[column]string{
		{"assistant_batches", chatColumn}:     "the model is writing it, and what comes back is thrown away",
		{"assistant_spending", chatColumn}:    "the money is spent, and counts towards the limits",
		{"connected_communities", chatColumn}: "the communities are still connected",
		{"link_codes", chatColumn}:            "it is a private chat",
		{"linked_accounts", chatColumn}:       "it is a private chat",
		{"posts", "place"}:                    "it is the name that people read, and channel has the address",
		{"tasks", "channel"}:                  "people still have to do the task",
	}
}

// staysAfterMove has the tables whose rows do not follow a group into a
// community, and why.
func staysAfterMove() map[string]string {
	return map[string]string{
		"connected_communities": "the other side agreed with the group alone",
		"connected_feeds":       "the feed was opened to the group alone",
		"connection_codes":      "the code was for the group alone",
		"module_places":         "the kit records here where each chat is",
		"offered_roles":         "only Discord has roles, and its channels do not move",
	}
}

const (
	forgetting = "forget"

	gone      = string(fake.General)
	remaining = "remaining"
	unrelated = "unrelated"

	chatColumn      = "chat"
	communityColumn = "community"
	integer         = "INTEGER"
)

// column is a column of a table that names a chat, or a community.
type column struct{ table, name string }

func (c column) String() string { return c.table + "." + c.name }

// keepers are the bots whose modules, together, have every table that names a chat.
func keepers() map[string]botkit.Bot {
	return map[string]botkit.Bot{
		"public": {
			Name: "public", Platforms: []messaging.Platform{discord.Platform()},
			Modules: []module.New{
				assistant.New, connect.New, events.New, identity.New, lighthouse.New, moderation.New, notion.New, places.New,
				posts.New, roles.New, sheets.New, spam.New, stickers.New, tasks.New, tickets.New, tone.New,
			},
		},
		"azumi": azumi.Bot(),
	}
}

// open runs bot in a group, with a command that forgets the chat it is written
// in. It returns the database too, to fill tables without knowing their modules.
func open(t *testing.T, bot botkit.Bot) (*botkittest.Room, *sql.DB) {
	t.Helper()

	var database *sql.DB

	if bot.Commands != nil {
		bot.Commands = []string{forgetting}
	}

	bot.Modules = append(slices.Clone(bot.Modules), func(_ context.Context, host module.Host) (module.Module, error) {
		database = host.Database

		return module.Module{Name: "forgetful", Commands: []module.Command{{
			Name: forgetting, Description: "Forget this chat", Usage: forgetting,
			Run: func(ctx context.Context, req module.Request) error { return req.Forget(ctx, req.Message.Chat) },
		}}}, nil
	})

	room := botkittest.NewGroup(t, bot,
		botkittest.Setting("ASSISTANT_API_KEY", "key"), botkittest.Setting("AZUMI_API_KEY", "key"),
		botkittest.Setting("NOTION_TOKENS", "work=key"),
		botkittest.Setting("BOTKIT_SITE_PASSWORD", "a-password-of-the-test"))

	return room, database
}

func TestNoTableStillNamesAChatThatIsGone(t *testing.T) {
	t.Parallel()

	for name, bot := range keepers() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room, database := open(t, bot)
			room.Write("ana", "hello")

			seeded := columns(t, database, isLeftByDeletion)
			fill(t, database, seeded)

			if got := room.Write("owner", "!"+forgetting); got.Reaction == "❌" {
				t.Fatalf("the bot did not forget the chat: %s", got.Text())
			}

			expectOnlyOthers(t, database, seeded)
		})
	}
}

func TestEverythingOfAGroupFollowsItIntoACommunity(t *testing.T) {
	t.Parallel()

	for name, bot := range keepers() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			room, database := open(t, bot)

			seeded := columns(t, database, namesACommunity)
			fill(t, database, seeded)

			// The first message tells the bot that the group is in a community.
			room.Write("ana", "hello")

			expectOnlyOthers(t, database, seeded)

			for _, each := range seeded {
				if count(t, database, each, string(fake.Community)) == 0 {
					t.Errorf("%s did not follow the group", each)
				}
			}
		})
	}
}

// fill gives each column a row that names gone and one that names remaining.
func fill(t *testing.T, database *sql.DB, seeded []column) {
	t.Helper()

	for _, each := range seeded {
		seed(t, database, each, gone)
		seed(t, database, each, remaining)
	}
}

func expectOnlyOthers(t *testing.T, database *sql.DB, seeded []column) {
	t.Helper()

	for _, each := range seeded {
		if count(t, database, each, gone) != 0 {
			t.Errorf("%s still has the old address", each)
		}

		if count(t, database, each, remaining) == 0 {
			t.Errorf("%s lost the row of another place", each)
		}
	}
}

func namesACommunity(c column) bool {
	return c.name == communityColumn && staysAfterMove()[c.table] == ""
}

func isLeftByDeletion(c column) bool { return namesAChat(c) && staysAfterDeletion()[c] == "" }

func namesAChat(c column) bool {
	return slices.ContainsFunc([]string{chatColumn, "channel", "place", "source", "target"}, func(ending string) bool {
		return strings.HasSuffix(c.name, ending)
	})
}

// columns are those of the database that match.
func columns(t *testing.T, database *sql.DB, match func(column) bool) []column {
	t.Helper()

	var found []column

	query(t, database, func(scan func(...any)) {
		var each column

		scan(&each.table, &each.name)

		if match(each) {
			found = append(found, each)
		}
	}, `SELECT t.name, c.name FROM pragma_table_list t, pragma_table_info(t.name) c WHERE t.type = 'table' ORDER BY t.name, c.cid`)

	if len(found) == 0 {
		t.Fatal("no table has such a column")
	}

	return found
}

// field is a column as SQLite describes it. parent is the table it refers to.
type field struct {
	name, kind, parent string
	key                int
}

// isNumbered says that SQLite numbers the rows by this field.
func (f field) isNumbered() bool { return f.kind == integer && f.key == 1 && f.parent == "" }

func fields(t *testing.T, database *sql.DB, table string) []field {
	t.Helper()

	var found []field

	query(t, database, func(scan func(...any)) {
		var each field

		scan(&each.name, &each.kind, &each.key, &each.parent)

		found = append(found, each)
	}, `SELECT c.name, c.type, c.pk, coalesce(f."table", '')
FROM pragma_table_info(?1) c LEFT JOIN pragma_foreign_key_list(?1) f ON f."from" = c.name ORDER BY c.cid`, table)

	return found
}

// seed adds a row to the table of where, with address in that column and made-up
// values in the others.
func seed(t *testing.T, database *sql.DB, where column, address string) {
	t.Helper()

	var (
		names  []string
		values []any
	)

	for _, each := range fields(t, database, where.table) {
		if each.name != where.name && each.isNumbered() {
			continue
		}

		names = append(names, each.name)
		values = append(values, madeUp(t, database, where, each, address))
	}

	marks := strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ")

	_, err := database.ExecContext(t.Context(),
		fmt.Sprintf(`INSERT OR REPLACE INTO %s (%s) VALUES (%s)`, where.table, strings.Join(names, ", "), marks), values...)
	if err != nil {
		t.Fatalf("seed %s: %v", where, err)
	}
}

// madeUp returns what each holds in the row that has address in the column where.
func madeUp(t *testing.T, database *sql.DB, where column, each field, address string) any {
	t.Helper()

	isPlace := namesAChat(column{name: each.name})

	switch {
	case each.name == where.name:
		return address
	case each.parent != "":
		seed(t, database, column{table: each.parent, name: where.name}, address)

		return number(t, database, `SELECT max(id) FROM `+each.parent)
	case each.kind == integer:
		return 1
	case isPlace && where.name == communityColumn:
		// A group of no community is its own.
		return address
	case isPlace || each.name == communityColumn:
		return unrelated + where.name + address
	default:
		return where.name + address + each.name
	}
}

func count(t *testing.T, database *sql.DB, where column, address string) int {
	t.Helper()

	return number(t, database, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = ?`, where.table, where.name), address)
}

func number(t *testing.T, database *sql.DB, text string, values ...any) int {
	t.Helper()

	var found int

	query(t, database, func(scan func(...any)) { scan(&found) }, text, values...)

	return found
}

// query calls each for every row.
func query(t *testing.T, database *sql.DB, each func(scan func(...any)), text string, values ...any) {
	t.Helper()

	rows, err := database.QueryContext(t.Context(), text, values...)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}

	defer func() {
		err := rows.Close()
		if err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}()

	for rows.Next() {
		each(func(into ...any) {
			err := rows.Scan(into...)
			if err != nil {
				t.Fatalf("%s: %v", text, err)
			}
		})
	}

	err = rows.Err()
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
}
