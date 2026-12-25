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

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	unnamed = "sticker"

	maxLooks  = 3
	lookAgain = time.Hour
)

// Every chat uses the same stickers. chat is where one was first seen, and digest is
// of its picture and its sound as they were sent. One without an about waits for the
// model to look at it from look_at on, which looks counts. Times are Unix seconds.
const shelfSchema = `
CREATE TABLE IF NOT EXISTS azumi_stickers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    digest BLOB NOT NULL UNIQUE,
    chat TEXT NOT NULL,
    name TEXT NOT NULL,
    about TEXT NOT NULL,
    picture BLOB NOT NULL,
    animated INTEGER NOT NULL,
    sound BLOB,
    sound_mime TEXT NOT NULL,
    seconds INTEGER NOT NULL,
    looks INTEGER NOT NULL DEFAULT 0,
    look_at INTEGER NOT NULL DEFAULT 0,
    at INTEGER NOT NULL
);
`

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

type shelf struct{ database *sql.DB }

// add keeps made, or finds it when it is there already. A new name takes the place of
// the old one, and a new about only that of none.
func (s shelf) add(ctx context.Context, one kept, made messaging.Sticker) (kept, error) {
	var sound messaging.Audio
	if made.Sound != nil {
		sound = *made.Sound
	}

	picture, heard := sha256.Sum256(made.Data), sha256.Sum256(sound.Data)
	digest := append(picture[:], heard[:]...)

	err := s.database.QueryRowContext(ctx, `
INSERT INTO azumi_stickers (digest, chat, name, about, picture, animated, sound, sound_mime, seconds, at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (digest) DO UPDATE SET
    name = CASE excluded.name WHEN '' THEN name ELSE excluded.name END,
    about = CASE about WHEN '' THEN excluded.about ELSE about END
RETURNING id, name, about`,
		digest, one.chat, one.name, one.about, made.Data, made.Animated, sound.Data, sound.MIME, sound.Seconds, one.at.Unix(),
	).Scan(&one.id, &one.name, &one.about)
	if err != nil {
		return kept{}, fmt.Errorf("keep a sticker: %w", err)
	}

	return one, nil
}

// take returns the sticker with its files.
func (s shelf) take(ctx context.Context, wanted int64) (kept, messaging.Sticker, error) {
	var (
		one   = kept{id: wanted}
		made  messaging.Sticker
		sound messaging.Audio
	)

	err := s.database.QueryRowContext(ctx, `
SELECT chat, name, about, picture, animated, sound, sound_mime, seconds FROM azumi_stickers WHERE id = ?`, wanted).
		Scan(&one.chat, &one.name, &one.about, &made.Data, &made.Animated, &sound.Data, &sound.MIME, &sound.Seconds)
	if errors.Is(err, sql.ErrNoRows) {
		return kept{}, messaging.Sticker{}, noSticker(one.number())
	}

	if err != nil {
		return kept{}, messaging.Sticker{}, fmt.Errorf("read a sticker: %w", err)
	}

	if sound.Data != nil {
		one.hasSound, made.Sound = true, &sound
	}

	return one, made, nil
}

// newest lists up to most stickers, or all with -1, and leaves out those of except.
func (s shelf) newest(ctx context.Context, most int, except ...int64) ([]kept, error) {
	return module.Read(ctx, s.database, func(rows *sql.Rows) (kept, error) {
		var (
			one kept
			at  int64
		)

		err := rows.Scan(&one.id, &one.chat, &one.name, &one.about, &one.hasSound, &at)
		one.at = time.Unix(at, 0)

		return one, err
	}, `
SELECT id, chat, name, about, sound IS NOT NULL, at FROM azumi_stickers
WHERE id NOT IN (SELECT value FROM json_each(?)) ORDER BY id DESC LIMIT ?`, list(except), most)
}

// unseen lists up to most stickers that the model should look at now.
func (s shelf) unseen(ctx context.Context, now time.Time, most int) ([]int64, error) {
	return module.Read(ctx, s.database, scanNumber,
		`SELECT id FROM azumi_stickers WHERE about = '' AND looks < ? AND look_at <= ? ORDER BY id LIMIT ?`,
		maxLooks, now.Unix(), most)
}

// fitting lists the newest stickers, up to most of them, whose pictures together have
// no more than size bytes.
func (s shelf) fitting(ctx context.Context, size, most int) ([]int64, error) {
	return module.Read(ctx, s.database, scanNumber, `
SELECT id FROM (SELECT id, sum(length(picture)) OVER (ORDER BY id DESC) AS size FROM azumi_stickers)
WHERE size <= ? ORDER BY id DESC LIMIT ?`, size, most)
}

func (s shelf) count(ctx context.Context) (int, error) {
	return countRows(ctx, s.database, `SELECT count(*) FROM azumi_stickers`)
}

// looking counts a look, so that one which fails is not repeated at once.
func (s shelf) looking(ctx context.Context, id int64, now time.Time) error {
	_, err := module.Change(ctx, s.database,
		`UPDATE azumi_stickers SET looks = looks + 1, look_at = ? WHERE id = ?`, now.Add(lookAgain).Unix(), id)

	return err
}

// describe saves what the model saw. A name that someone gave stays.
func (s shelf) describe(ctx context.Context, id int64, name, about string) error {
	_, err := module.Change(ctx, s.database,
		`UPDATE azumi_stickers SET name = CASE name WHEN '' THEN ? ELSE name END, about = ? WHERE id = ?`, name, about, id)

	return err
}

func (s shelf) rename(ctx context.Context, id int64, name string) error {
	isThere, err := module.Change(ctx, s.database, `UPDATE azumi_stickers SET name = ? WHERE id = ?`, name, id)
	if err == nil && !isThere {
		return noSticker((&kept{id: id}).number())
	}

	return err
}

func (s shelf) drop(ctx context.Context, id int64) error {
	_, err := module.Change(ctx, s.database, `DELETE FROM azumi_stickers WHERE id = ?`, id)

	return err
}
