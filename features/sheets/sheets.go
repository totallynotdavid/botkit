// Package sheets is the module that lets an AI read any public Google sheet, and
// read and write the private ones that the operator connects to a chat.
package sheets

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/risinghq/botkit/internal/rest"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	timeout = 30 * time.Second

	schema = `CREATE TABLE IF NOT EXISTS sheets_connected (
	chat  TEXT NOT NULL,
	name  TEXT NOT NULL COLLATE NOCASE,
	sheet TEXT NOT NULL,
	PRIMARY KEY (chat, name)
)`
)

type sheets struct {
	public public
	// private is nil without the key of a Google account.
	private *private
	shelf   shelf
	// isByLink lets the link of a sheet open it for any chat.
	isByLink bool
}

// New is a module.New. It reads public sheets without any setting. For the rest,
// GOOGLE_SERVICE_ACCOUNT is the path of the key of a Google service account.
func New(ctx context.Context, host module.Host) (module.Module, error) {
	return build(ctx, host, false)
}

// ByLink is New for a bot whose chats all trust each other. Whoever has the link
// of a sheet that was shared with the account of the bot reads and changes it from
// any chat, and the bot writes without asking first.
func ByLink(ctx context.Context, host module.Host) (module.Module, error) {
	return build(ctx, host, true)
}

func build(ctx context.Context, host module.Host, isByLink bool) (module.Module, error) {
	_, err := host.Database.ExecContext(ctx, schema)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the table of sheets: %w", err)
	}

	feature := &sheets{
		shelf: shelf{database: host.Database}, isByLink: isByLink,
		public: public{
			http: &http.Client{Timeout: timeout},
			url:  host.Env.String("SHEETS_PUBLIC_URL", "https://docs.google.com"),
		},
	}

	if path := host.Env.String("GOOGLE_SERVICE_ACCOUNT", ""); path != "" {
		feature.private, err = openPrivate(ctx, path, host.Env.String("SHEETS_API_URL", "https://sheets.googleapis.com/v4"))
		if err != nil {
			return module.Module{}, err
		}
	}

	about := "Reads Google Sheets that are public, and writes in those that you connect to a chat."
	if isByLink {
		about = "Reads Google Sheets by their link, and writes in those that are shared with the bot."
	}

	return module.Module{
		Name:     "sheets",
		About:    about,
		Tools:    feature.tools(),
		Page:     feature.page(),
		OnDelete: forgetChat,
	}, nil
}

// openPrivate reads the key of a service account, a file that Google gives.
func openPrivate(ctx context.Context, path, url string) (*private, error) {
	key, err := os.ReadFile(path) // #nosec G304 -- the operator names it.
	if err != nil {
		return nil, fmt.Errorf("read GOOGLE_SERVICE_ACCOUNT: %w", err)
	}

	account, err := google.JWTConfigFromJSON(key, "https://www.googleapis.com/auth/spreadsheets")
	if err != nil {
		return nil, fmt.Errorf("GOOGLE_SERVICE_ACCOUNT is not the key of a service account: %w", err)
	}

	// The client asks for a new token whenever the last one ends, long after New.
	life := context.WithValue(context.WithoutCancel(ctx), oauth2.HTTPClient, &http.Client{Timeout: timeout})
	client := account.Client(life)
	client.Timeout = timeout

	return &private{Client: rest.Client{HTTP: client, URL: url}, email: account.Email}, nil
}

// shelf keeps which sheets each chat has, and their names there.
type shelf struct{ database *sql.DB }

type connected struct {
	Name  string `json:"name"`
	Sheet string `json:"sheet"`
}

func (s shelf) list(ctx context.Context, chat messaging.Address) ([]connected, error) {
	var found string

	err := s.database.QueryRowContext(ctx, `SELECT json_group_array(json_object('name', name, 'sheet', sheet) ORDER BY name)
FROM sheets_connected WHERE chat = ?`, chat).Scan(&found)
	if err != nil {
		return nil, fmt.Errorf("list the sheets of a chat: %w", err)
	}

	var all []connected

	err = json.Unmarshal([]byte(found), &all)
	if err != nil {
		return nil, fmt.Errorf("read the sheets of a chat: %w", err)
	}

	return all, nil
}

func forgetChat(ctx context.Context, change *sql.Tx, place messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM sheets_connected WHERE chat = ?`, place)
	if err != nil {
		return fmt.Errorf("forget the sheets of a chat: %w", err)
	}

	return nil
}

var (
	sheetLink = regexp.MustCompile(`/spreadsheets/d/([\w-]{20,})`)
	tabInLink = regexp.MustCompile(`[?&#]gid=(\d+)`)
)

// ref is a sheet that someone names. Tab is the number that Google gives a tab,
// and is empty in a link to the whole sheet.
type ref struct{ id, tab string }

func refIn(link string) (ref, bool) {
	found := sheetLink.FindStringSubmatch(link)
	if len(found) == 0 {
		return ref{}, false
	}

	where := ref{id: found[1]}
	if tab := tabInLink.FindStringSubmatch(link); len(tab) > 0 {
		where.tab = tab[1]
	}

	return where, true
}

// find looks up what someone called a sheet: its name in the chat, or a link.
// The sheet is mine when the chat may use it through the account of the bot.
func (s *sheets) find(ctx context.Context, chat messaging.Address, called string) (where ref, mine bool, err error) {
	all, err := s.shelf.list(ctx, chat)
	if err != nil {
		return ref{}, false, err
	}

	where, isLink := refIn(called)

	names := make([]string, 0, len(all))

	for _, one := range all {
		if isLink && one.Sheet == where.id {
			return where, s.private != nil, nil
		}

		if strings.EqualFold(one.Name, strings.TrimSpace(called)) {
			return ref{id: one.Sheet}, s.private != nil, nil
		}

		names = append(names, one.Name)
	}

	if isLink {
		return where, s.isByLink && s.private != nil, nil
	}

	if len(names) == 0 {
		return ref{}, false, messaging.Refuse("This chat has no sheets of its own. Ask for a link to the sheet.")
	}

	return ref{}, false, messaging.Refuse("The sheets of this chat are: %s. For another, ask for its link.", strings.Join(names, ", "))
}

// writable is find for a sheet that the chat may change.
func (s *sheets) writable(ctx context.Context, chat messaging.Address, called string) (ref, error) {
	where, mine, err := s.find(ctx, chat, called)
	if err != nil {
		return ref{}, err
	}

	if !mine {
		return ref{}, messaging.Refuse("The bot cannot write in that sheet from this chat. Whoever runs the bot can connect it on the bot's website.")
	}

	return where, nil
}
