package azumi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
)

const (
	unnamed = "sticker"

	maxLooks  = 3
	lookAgain = time.Hour
)

// kept is a sticker of the shelf without its files.
type kept struct {
	id          int64
	chat        messaging.Address
	name, about string
	hasSound    bool
	at          time.Time
}

// number is how the model and the operator call it.
func (k *kept) number() string { return "s" + strconv.FormatInt(k.id, 10) }

func (k *kept) title() string {
	if k.name == "" {
		return unnamed
	}

	return k.name
}

// line is how the model reads of it in a list.
func (k *kept) line() string {
	line := "- [" + k.number() + "] " + k.title()

	if k.hasSound {
		line += " (plays a sound)"
	}

	if k.about != "" {
		line += ": " + k.about
	}

	return line
}

// numbered reads what number wrote, and the forms that a model makes of it.
func numbered(written string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimPrefix(strings.ToLower(strings.Trim(written, "[] ")), "s"), 10, 64)
	if err != nil {
		return 0, noSticker(written)
	}

	return id, nil
}

func noSticker(number string) error {
	return messaging.Refuse("There is no sticker %s. Pick one from the list.", number)
}

// shelf is the only one that reads and writes the stickers.
type shelf struct{ tables *tables.Store }

// add keeps made, or finds it when it is there already. A new name takes the place of
// the old one, and a new about only that of none.
func (s shelf) add(ctx context.Context, one kept, made messaging.Sticker) (kept, error) {
	var sound messaging.Audio
	if made.Sound != nil {
		sound = *made.Sound
	}

	picture, heard := sha256.Sum256(made.Data), sha256.Sum256(sound.Data)

	saved, err := s.tables.KeepSticker(ctx, tables.KeepStickerParams{
		Digest: append(picture[:], heard[:]...), Chat: one.chat, Name: one.name, About: one.about,
		Picture: made.Data, Animated: made.Animated,
		Sound: sound.Data, SoundMime: sound.MIME, Seconds: sound.Seconds, At: one.at.Unix(),
	})
	if err != nil {
		return kept{}, fmt.Errorf("keep a sticker: %w", err)
	}

	one.id, one.name, one.about = saved.ID, saved.Name, saved.About

	return one, nil
}

// take returns the sticker with its files.
func (s shelf) take(ctx context.Context, wanted int64) (kept, messaging.Sticker, error) {
	one := kept{id: wanted}

	row, err := s.tables.StickerWith(ctx, wanted)
	if errors.Is(err, sql.ErrNoRows) {
		return kept{}, messaging.Sticker{}, noSticker(one.number())
	}

	if err != nil {
		return kept{}, messaging.Sticker{}, fmt.Errorf("read a sticker: %w", err)
	}

	one.chat, one.name, one.about, one.hasSound = row.Chat, row.Name, row.About, row.Sound != nil
	made := messaging.Sticker{Data: row.Picture, Animated: row.Animated}

	if one.hasSound {
		made.Sound = &messaging.Audio{Data: row.Sound, MIME: row.SoundMime, Seconds: row.Seconds}
	}

	return one, made, nil
}

// newest lists up to most stickers, or all with -1, and leaves out those of except.
func (s shelf) newest(ctx context.Context, most int, except ...int64) ([]kept, error) {
	rows, err := s.tables.NewestStickers(ctx, tables.NewestStickersParams{Except: list(except), Most: int64(most)})

	return each(rows, func(row *tables.NewestStickersRow) kept {
		return kept{
			id: row.ID, chat: row.Chat, name: row.Name, about: row.About, hasSound: row.HasSound, at: time.Unix(row.At, 0),
		}
	}), err
}

// unseen lists up to most stickers that the model should look at now.
func (s shelf) unseen(ctx context.Context, now time.Time, most int) ([]int64, error) {
	return s.tables.UnseenStickers(ctx, tables.UnseenStickersParams{Looks: maxLooks, Now: now.Unix(), Most: int64(most)})
}

// fitting lists the newest stickers, up to most of them, whose pictures together have
// no more than size bytes.
func (s shelf) fitting(ctx context.Context, size, most int) ([]int64, error) {
	return s.tables.FittingStickers(ctx, tables.FittingStickersParams{Size: int64(size), Most: int64(most)})
}

func (s shelf) count(ctx context.Context) (int, error) { return whole(s.tables.CountStickers(ctx)) }

// looking counts a look, so that one which fails is not repeated at once.
func (s shelf) looking(ctx context.Context, id int64, now time.Time) error {
	return s.tables.LookAtSticker(ctx, tables.LookAtStickerParams{LookAt: now.Add(lookAgain).Unix(), ID: id})
}

// describe saves what the model saw. A name that someone gave stays.
func (s shelf) describe(ctx context.Context, id int64, name, about string) error {
	return s.tables.DescribeSticker(ctx, tables.DescribeStickerParams{Name: name, About: about, ID: id})
}

func (s shelf) rename(ctx context.Context, id int64, name string) error {
	isThere, err := changed(s.tables.RenameSticker(ctx, tables.RenameStickerParams{Name: name, ID: id}))
	if err == nil && !isThere {
		return noSticker((&kept{id: id}).number())
	}

	return err
}

func (s shelf) drop(ctx context.Context, id int64) error { return s.tables.RemoveSticker(ctx, id) }

// forgetStickerChat keeps the stickers of a deleted chat, because every chat uses
// them.
func forgetStickerChat(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).ForgetStickerChat(ctx, chat)
	if err != nil {
		return fmt.Errorf("forget where stickers came from: %w", err)
	}

	return nil
}
