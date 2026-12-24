package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // for a host without the timezone database.

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const zonesSchema = `
CREATE TABLE IF NOT EXISTS assistant_zones (
    chat TEXT PRIMARY KEY,
    zone TEXT NOT NULL
);
`

const zoneUnknown = "I do not know the timezone of this chat. Tag me and say which city you are in, then try again."

// momentLayout has the weekday, because the model can get it wrong.
const momentLayout = "Monday, 2 January 2006, 15:04"

type zones struct {
	database *sql.DB
}

// of is the timezone of chat, or nil until someone tells it.
func (z zones) of(ctx context.Context, chat messaging.Address) (*time.Location, error) {
	var name string

	err := z.database.QueryRowContext(ctx, `SELECT zone FROM assistant_zones WHERE chat = ?`, chat).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // most chats have none, and that is no failure.
	}

	if err != nil {
		return nil, fmt.Errorf("read the timezone of a chat: %w", err)
	}

	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("load the timezone of a chat: %w", err)
	}

	return zone, nil
}

func (z zones) tools() []module.Tool {
	type place struct {
		Zone string `about:"An IANA name, such as America/Lima"`
	}

	return []module.Tool{{
		Name:        "set_timezone",
		Description: "Set the timezone of this chat, once someone says where they are.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked place) (string, error) {
			return z.set(ctx, req.Message, asked.Zone)
		}),
	}}
}

func (z zones) set(ctx context.Context, msg messaging.Message, name string) (string, error) {
	zone, err := time.LoadLocation(name)
	if err != nil || name == "" || zone == time.Local { //nolint:gosmopolitan // it refuses "Local", the clock of the host.
		return "", messaging.Refuse("There is no timezone %q. Use an IANA name, such as America/Lima.", name)
	}

	_, err = module.Change(ctx, z.database, `INSERT OR REPLACE INTO assistant_zones (chat, zone) VALUES (?, ?)`,
		msg.Chat, zone.String())
	if err != nil {
		return "", err
	}

	return "Saved. There it is " + msg.Time.In(zone).Format(momentLayout) + ".", nil
}
