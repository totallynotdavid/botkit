// Package features has modules ready to use in a bot.
package features

import (
	"context"

	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/internal/module/connect"
	"github.com/totallynotdavid/botkit/internal/module/events"
	"github.com/totallynotdavid/botkit/internal/module/identity"
	"github.com/totallynotdavid/botkit/internal/module/moderation"
	"github.com/totallynotdavid/botkit/internal/module/places"
	"github.com/totallynotdavid/botkit/internal/module/posts"
	"github.com/totallynotdavid/botkit/internal/module/roles"
	"github.com/totallynotdavid/botkit/internal/module/say"
	"github.com/totallynotdavid/botkit/internal/module/stickers"
	"github.com/totallynotdavid/botkit/internal/module/tasks"
	"github.com/totallynotdavid/botkit/internal/module/transcribe"
	"github.com/totallynotdavid/botkit/internal/module/welcome"
)

// Connect lets the admins of two communities connect them, on one service or on
// two, and announces once in all the communities connected to one.
func Connect(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return connect.New(ctx, host)
}

// Events plans events, collects who goes, and reminds them. It needs Posts in the
// same bot, whose timezone command says what clock a community is on. With Connect
// the connected communities are invited too, and with Identity a person with
// linked accounts counts once.
func Events(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return events.New(ctx, host)
}

// Identity lets a person link the accounts they have on several services, once
// they prove they own each.
func Identity(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return identity.New(ctx, host)
}

// Moderation warns, times out and kicks members, and keeps a log of it.
func Moderation(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return moderation.New(ctx, host)
}

// Places makes groups, channels and communities from the chat.
func Places(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return places.New(ctx, host)
}

// Posts writes in a chat on a schedule.
func Posts(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return posts.New(ctx, host)
}

// Roles lets members pick roles, and gives one to whoever joins.
func Roles(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return roles.New(ctx, host)
}

// Say turns text into voice notes. It has no command until the operator sets
// BOTKIT_TTS_URL.
func Say(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return say.New(ctx, host)
}

// Stickers turns attached or replied images, GIFs and short videos into WebP
// stickers using ffmpeg.
func Stickers(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return stickers.New(ctx, host)
}

// Tasks tells members what they have to do, from the chat or over HTTP, and they
// mark it done. Add Identity so a person can answer from any account.
func Tasks(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return tasks.New(ctx, host)
}

// Transcribe writes down the voice message a person replies to, or the Discord
// call they are in. It has no command until the operator sets
// BOTKIT_TRANSCRIBE_URL.
func Transcribe(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return transcribe.New(ctx, host)
}

// Welcome greets whoever joins.
func Welcome(ctx context.Context, host botkit.Host) (botkit.Module, error) {
	return welcome.New(ctx, host)
}
