package module

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
)

const (
	peopleSchema = `
CREATE TABLE IF NOT EXISTS module_people (
    address TEXT PRIMARY KEY,
    name TEXT NOT NULL
);
`

	// keepNames is how long the names of a community are not asked for again.
	keepNames = 10 * time.Minute
)

// Visit is the operator looking at the website. It turns the addresses that a
// module keeps into names.
type Visit struct {
	Transport messaging.Transport
	// Now is when the operator looks.
	Now time.Time

	directory *directory
}

// Chat names a chat or a community, such as "#general, Plaza".
func (v Visit) Chat(ctx context.Context, address messaging.Address) string {
	return v.directory.chat(ctx, v.Transport, address)
}

// Person names someone who has written to the bot.
func (v Visit) Person(ctx context.Context, address messaging.Address) string {
	return cmp.Or(v.directory.person(ctx, address), short(address))
}

// NamedPerson is someone who has written to the bot.
type NamedPerson struct {
	Address messaging.Address `json:"address"`
	Name    string            `json:"name"`
}

// People are all who have written to the bot, by name.
func (v Visit) People(ctx context.Context) ([]NamedPerson, error) {
	rows, err := v.directory.database.QueryContext(ctx,
		`SELECT address, name FROM module_people ORDER BY name COLLATE NOCASE, address`)
	if err != nil {
		return nil, fmt.Errorf("read the people: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	people := []NamedPerson{}

	for rows.Next() {
		var one NamedPerson

		err := rows.Scan(&one.Address, &one.Name)
		if err != nil {
			return nil, fmt.Errorf("read a person: %w", err)
		}

		people = append(people, one)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the people: %w", err)
	}

	return people, nil
}

// NamedChat is a chat that the bot knows.
type NamedChat struct {
	Address messaging.Address `json:"address"`
	Name    string            `json:"name"`
}

// Chats are the group chats where the bot has been, by name.
func (v Visit) Chats(ctx context.Context) ([]NamedChat, error) {
	rows, err := v.directory.database.QueryContext(ctx, `SELECT chat FROM module_places`)
	if err != nil {
		return nil, fmt.Errorf("read the chats: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	chats := []NamedChat{}

	for rows.Next() {
		var one NamedChat

		err := rows.Scan(&one.Address)
		if err != nil {
			return nil, fmt.Errorf("read a chat: %w", err)
		}

		chats = append(chats, one)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the chats: %w", err)
	}

	for index := range chats {
		chats[index].Name = v.Chat(ctx, chats[index].Address)
	}

	slices.SortFunc(chats, func(one, other NamedChat) int { return cmp.Compare(one.Name, other.Name) })

	return chats, nil
}

// directory keeps the names of the people who write to the bot, because no
// service can be asked for them later. It does so only in a bot with a website.
type directory struct {
	database *sql.DB
	keeps    bool

	mu          sync.Mutex
	people      map[messaging.Address]string
	communities map[messaging.Address]community
}

type community struct {
	name  string
	chats map[messaging.Address]string
	until time.Time
}

func openDirectory(ctx context.Context, database *sql.DB, keeps bool) (*directory, error) {
	_, err := database.ExecContext(ctx, peopleSchema)
	if err != nil {
		return nil, fmt.Errorf("create the table of people: %w", err)
	}

	return &directory{
		database: database, keeps: keeps,
		people: map[messaging.Address]string{}, communities: map[messaging.Address]community{},
	}, nil
}

// meet keeps the name of who wrote msg.
func (d *directory) meet(ctx context.Context, msg messaging.Message) error {
	if !d.keeps || msg.PushName == "" || msg.User == "" {
		return nil
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.people[msg.User] == msg.PushName {
		return nil
	}

	_, err := d.database.ExecContext(ctx, `INSERT OR REPLACE INTO module_people (address, name) VALUES (?, ?)`,
		msg.User, msg.PushName)
	if err != nil {
		return fmt.Errorf("keep the name of someone: %w", err)
	}

	d.people[msg.User] = msg.PushName

	return nil
}

func (d *directory) person(ctx context.Context, address messaging.Address) string {
	var name string

	err := d.database.QueryRowContext(ctx, `SELECT name FROM module_people WHERE address = ?`, address).Scan(&name)
	if err != nil {
		return ""
	}

	return name
}

// chat falls back to the address, because a page is of use without names too.
func (d *directory) chat(ctx context.Context, transport messaging.Transport, address messaging.Address) string {
	whole := address

	// A chat without a row is a direct one, or a community itself.
	err := d.database.QueryRowContext(ctx, `SELECT community FROM module_places WHERE chat = ?`, address).Scan(&whole)
	if err != nil {
		if name := d.person(ctx, address); name != "" {
			return "Direct chat with " + name
		}
	}

	found := d.community(ctx, transport, whole)
	name := found.chats[address]

	switch {
	case name == "" || name == found.name:
		return cmp.Or(found.name, short(address))
	case found.name == "":
		return name
	default:
		return name + ", " + found.name
	}
}

func (d *directory) community(ctx context.Context, transport messaging.Transport, address messaging.Address) community {
	d.mu.Lock()
	defer d.mu.Unlock()

	known, found := d.communities[address]
	if found && time.Now().Before(known.until) {
		return known
	}

	known = community{chats: map[messaging.Address]string{}, until: time.Now().Add(keepNames)}

	service, err := messaging.CommunityAt(transport, address)
	if err == nil {
		known.ask(ctx, service, address)
	}

	d.communities[address] = known

	return known
}

func (c *community) ask(ctx context.Context, service messaging.Community, address messaging.Address) {
	name, err := service.CommunityName(ctx, address)
	if err == nil {
		c.name = name
	}

	channels, ok := service.(messaging.Channels)
	if !ok {
		return
	}

	chats, err := channels.ListChannels(ctx, address)
	if err != nil {
		return
	}

	for _, chat := range chats {
		c.chats[chat.Address] = chat.Name
	}
}

// short is what people know of an address: a number.
func short(address messaging.Address) string {
	number, _, _ := strings.Cut(string(address), "@")

	return number
}
