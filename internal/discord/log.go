package discord

import (
	"context"
	"log/slog"
)

// withoutDebug drops debug records. disgo's hold every payload it sends and
// receives, and so the bot's token and what members write.
type withoutDebug struct {
	next slog.Handler
}

func (h withoutDebug) Enabled(ctx context.Context, level slog.Level) bool {
	return level > slog.LevelDebug && h.next.Enabled(ctx, level)
}

func (h withoutDebug) Handle(ctx context.Context, record slog.Record) error {
	return h.next.Handle(ctx, record) //nolint:wrapcheck // the wrapper must look like the handler it wraps.
}

func (h withoutDebug) WithAttrs(attrs []slog.Attr) slog.Handler {
	return withoutDebug{next: h.next.WithAttrs(attrs)}
}

func (h withoutDebug) WithGroup(name string) slog.Handler {
	return withoutDebug{next: h.next.WithGroup(name)}
}
