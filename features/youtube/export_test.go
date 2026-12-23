package youtube

import (
	"context"

	"github.com/risinghq/botkit/module"
)

// Using is New with the yt-dlp at path.
func Using(path string) module.New {
	return func(_ context.Context, host module.Host) (module.Module, error) { return using(path, host) }
}
