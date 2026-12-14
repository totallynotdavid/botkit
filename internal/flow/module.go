package flow

import (
	"context"
	"fmt"
	"time"

	"github.com/totallynotdavid/botkit/internal/flow/fsm"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

// Module walks each person who writes to the bot in a direct chat through the
// flow of cfg, and writes again to the ones who asked for it.
func Module(cfg Config) module.New {
	return func(ctx context.Context, host module.Host) (module.Module, error) {
		actions := NewActions(cfg.VoucherDir)

		definition, err := load(cfg.File, actions)
		if err != nil {
			return module.Module{}, err
		}

		store, err := NewStore(ctx, host.Database)
		if err != nil {
			return module.Module{}, fmt.Errorf("set up flow store: %w", err)
		}

		app := New(definition, store, actions, cfg, host.Log)

		return module.Module{
			OnMessage: app.Handle,
			Wants:     func(msg messaging.Message) bool { return !msg.Group },
			Jobs:      []module.Job{followUpJob(app)},
		}, nil
	}
}

// followUpJob writes to the users who asked to hear from the bot again. The app
// decides who is due; the job only wakes it.
func followUpJob(app *App) module.Job {
	return module.Job{
		Name:  "follow-up",
		Every: time.Hour,
		Run: func(ctx context.Context, transport messaging.Transport, now time.Time) error {
			_, err := app.FollowUp(ctx, transport, now)
			if err != nil {
				return fmt.Errorf("follow up: %w", err)
			}

			return nil
		},
	}
}

// load reads the flow file at path, or returns the selected built-in flow when
// path is empty. A path that cannot be loaded is an error, so a typo in
// FLOW_FILE never serves a built-in flow to real users.
func load(path string, actions *Actions) (*fsm.Flow, error) {
	if path == "" {
		definition, err := fsm.EngagingExample(actions.Knows)
		if err != nil {
			return nil, fmt.Errorf("load built-in flow: %w", err)
		}

		return definition, nil
	}

	definition, err := fsm.Load(path, actions.Knows)
	if err != nil {
		return nil, fmt.Errorf("load %s %q: %w", KeyFile, path, err)
	}

	return definition, nil
}
