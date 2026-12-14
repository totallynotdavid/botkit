package botkit_test

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/features/posts"
	"github.com/totallynotdavid/botkit/features/welcome"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

// A bot whose members thank each other. It adds its own module to two ready
// ones, and runs on both services.
func Example() {
	botkit.Main(botkit.Bot{
		Name:      "kudos",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform()},
		Modules:   []module.New{newKudos, welcome.New, posts.New},
	})
}

type kudos struct {
	database *sql.DB
}

// newKudos creates the table of the module and describes its command.
func newKudos(ctx context.Context, host module.Host) (module.Module, error) {
	_, err := host.Database.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS kudos (
		community TEXT NOT NULL,
		member    TEXT NOT NULL,
		points    INTEGER NOT NULL,
		PRIMARY KEY (community, member)
	)`)
	if err != nil {
		return module.Module{}, fmt.Errorf("create the kudos table: %w", err)
	}

	feature := &kudos{database: host.Database}

	return module.Module{
		Commands: []module.Command{{
			Name:        "kudos",
			Description: "Thank a member",
			Usage:       "kudos <@member>",
			Examples:    []string{"kudos @ana"},
			Params: []messaging.Param{
				{Name: "member", Description: "Who to thank", Kind: messaging.Member, Required: true},
			},
			Run: feature.give,
		}},
	}, nil
}

func (k *kudos) give(ctx context.Context, req module.Request) error {
	if req.Args == "" {
		return req.Incomplete()
	}

	member, err := req.Member(ctx, req.Args)
	if err != nil {
		return err
	}

	if member.Address == req.Message.User {
		return messaging.Refuse("You cannot thank yourself.")
	}

	var points int

	err = k.database.QueryRowContext(ctx, `INSERT INTO kudos (community, member, points) VALUES (?, ?, 1)
		ON CONFLICT (community, member) DO UPDATE SET points = points + 1
		RETURNING points`, req.Message.Community, member.Address).Scan(&points)
	if err != nil {
		return fmt.Errorf("save kudos: %w", err)
	}

	return req.Reply(ctx, "%s now has %d kudos.", member.Mention, points)
}
