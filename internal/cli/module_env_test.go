package cli_test

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/totallynotdavid/botkit/internal/bot/fake"
	"github.com/totallynotdavid/botkit/internal/cli"
	"github.com/totallynotdavid/botkit/internal/config"
	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
	"github.com/totallynotdavid/botkit/whatsapp"
)

// The operator fixes every setting after one failed start, whichever module
// reads it.
func TestABotWithBadModuleSettingsNamesThemAllAndClosesWhatItBuilt(t *testing.T) {
	t.Parallel()

	closed := false
	modules := []module.New{
		func(_ context.Context, host module.Host) (module.Module, error) {
			host.Env.Required("ANSWERS_KEY")

			return module.Module{Close: func() error {
				closed = true

				return nil
			}}, nil
		},
		func(_ context.Context, host module.Host) (module.Module, error) {
			host.Env.Duration("DIGEST_EVERY", time.Hour, time.Minute)

			if host.Env.String("DIGEST_TITLE", "") != "News" {
				t.Error("the module did not read a setting that is set")
			}

			return module.Module{}, nil
		},
	}
	cmd := cli.Command{
		Name:      runTestName,
		Platforms: []messaging.Platform{whatsapp.Platform()},
		Configure: func(*config.Env) cli.Setup { return cli.Setup{Modules: modules} },
	}
	env := runEnvironment(t, map[string]string{"DIGEST_EVERY": "often", "DIGEST_TITLE": "News"})

	err := cli.Run(t.Context(), cmd, env, slog.New(slog.DiscardHandler),
		func(context.Context, *sql.DB, *slog.Logger) (messaging.Transport, error) { return fake.New(), nil })
	if err == nil || !strings.Contains(err.Error(), "ANSWERS_KEY") || !strings.Contains(err.Error(), "DIGEST_EVERY") {
		t.Errorf("Run() = %v, want it to name ANSWERS_KEY and DIGEST_EVERY", err)
	}

	if !closed {
		t.Error("the module that was built stayed open")
	}
}
