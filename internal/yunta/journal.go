package yunta

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	// keepDays is how long the bot keeps what people wrote.
	keepDays = 14

	pruneEvery   = time.Hour
	lookAtPhotos = 30 * time.Second
	photosAtOnce = 10
	photoTokens  = 1000
	maxNote      = 300
	// maxEntry is how many characters of one message the bot keeps.
	maxEntry = 1000
	// ownName is who wrote what the bot said.
	ownName = "Yunta"

	photoRules = `You describe pictures of a chat for someone who reads the chat later without them. Write one sentence and nothing else, in the language of the words that came with the picture, if any.
Lead with what carries information: what a screenshot, a document or a poster says, with its names, dates and amounts. Otherwise say who or what is there.`
)

// A row is a message that someone wrote in a chat that the bot reads along in. kind
// is empty for a text. for_bot is set on what people asked the bot and on what it said,
// which is no talk among people. note says what is in the picture, once the model
// looked at it. at is Unix seconds.
const journalSchema = `
CREATE TABLE IF NOT EXISTS yunta_journal (
    number INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    community TEXT NOT NULL,
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    for_bot INTEGER NOT NULL,
    kind TEXT NOT NULL,
    text TEXT NOT NULL,
    picture BLOB,
    note TEXT NOT NULL DEFAULT '',
    looks INTEGER NOT NULL DEFAULT 0,
    at INTEGER NOT NULL,
    UNIQUE (chat, id)
);
CREATE INDEX IF NOT EXISTS yunta_journal_chat ON yunta_journal (chat, number);
CREATE INDEX IF NOT EXISTS yunta_journal_at ON yunta_journal (at);
`

// journal is what people wrote in the chats that a feature reads along in, whether or
// not they tagged the bot.
type journal struct {
	database  *sql.DB
	model     ai.Model
	modelName string
	usage     usage
	log       *slog.Logger
	// readers report whether a feature reads along in a chat.
	readers []func(ctx context.Context, chat messaging.Address) (bool, error)
}

// entry is one message.
type entry struct {
	number           int64
	community        messaging.Address
	name, kind, text string
	note             string
	hasPicture       bool
	isForBot         bool
	at               time.Time
}

// line is what the model reads of one, with the time and what to call a picture.
func (e *entry) line(at, picture string) string {
	line := at + " " + e.name + ": " + e.text

	switch {
	case e.hasPicture && e.note != "":
		return line + " [" + picture + ": " + e.note + "]"
	case e.hasPicture:
		return line + " [" + picture + "]"
	case e.kind != "":
		return line + " [" + e.kind + "]"
	default:
		return line
	}
}

func (j *journal) module() module.Module {
	return module.Module{
		Overhear: j.write, Knows: j.known, OnDelete: deleteJournal,
		Carries: []module.Cargo{{
			Title: "Messages kept for summaries", Stays: "They are a record of their own chat, and the bot deletes them after two weeks.",
		}},
		Jobs: []module.Job{
			{Name: "look at new pictures", Every: lookAtPhotos, Run: j.lookAtNew},
			{Name: "forget old messages", Every: pruneEvery, Always: true, Run: j.prune},
		},
	}
}

func (j *journal) isRead(ctx context.Context, chat messaging.Address) (bool, error) {
	for _, reads := range j.readers {
		isRead, err := reads(ctx, chat)
		if err != nil || isRead {
			return isRead, err
		}
	}

	return false, nil
}

// known makes the bot honest with someone who asks whether it reads along.
func (j *journal) known(ctx context.Context, chat messaging.Address) (string, error) {
	isRead, err := j.isRead(ctx, chat)
	if err != nil || !isRead {
		return "", err
	}

	return fmt.Sprintf("Your operator has you read along in this chat. You keep what everyone writes here for %d days, "+
		"with the pictures. Say so when someone asks. You do not see all of it in this conversation.", keepDays), nil
}

func (j *journal) write(ctx context.Context, heard messaging.Overheard) error {
	isRead, err := j.isRead(ctx, heard.Chat)
	if err != nil || !isRead {
		return err
	}

	kind := kindOf(heard.Media)
	if kind == "" && strings.TrimSpace(heard.Text) == "" {
		return nil
	}

	_, err = j.database.ExecContext(ctx, `
INSERT OR IGNORE INTO yunta_journal (chat, community, id, name, for_bot, kind, text, picture, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		heard.Chat, heard.Community, heard.ID, module.Preview(heard.PushName), heard.ForBot(), kind, firstOf(heard.Text, maxEntry),
		j.pictureWith(ctx, heard), heard.Time.Unix())
	if err != nil {
		return fmt.Errorf("keep a message: %w", err)
	}

	return nil
}

// answered keeps what the bot said in the chat of msg, so that who reads the chat
// later sees what people were told.
func (j *journal) answered(ctx context.Context, msg messaging.Message, text string) error {
	isRead, err := j.isRead(ctx, msg.Chat)
	if err != nil || !isRead || text == "" {
		return err
	}

	_, err = j.database.ExecContext(ctx, `
INSERT INTO yunta_journal (chat, community, id, name, for_bot, kind, text, at) VALUES (?, ?, ?, ?, TRUE, '', ?, ?)`,
		msg.Chat, msg.Community, "own:"+rand.Text(), ownName, firstOf(text, maxEntry), msg.Time.Unix())
	if err != nil {
		return fmt.Errorf("keep what the bot said: %w", err)
	}

	return nil
}

func kindOf(media *messaging.Media) string {
	switch {
	case media == nil:
		return ""
	case media.IsAudio():
		return "recording"
	case media.Kind == messaging.MediaImage:
		return "picture"
	default:
		return string(media.Kind)
	}
}

// pictureWith is the picture of a message, which is worth keeping without it.
func (j *journal) pictureWith(ctx context.Context, heard messaging.Overheard) []byte {
	if heard.Media == nil || heard.Media.Kind != messaging.MediaImage {
		return nil
	}

	data, err := heard.Download(ctx, heard.Media)
	if err == nil {
		_, err = ai.NewPicture(data)
	}

	if err != nil {
		j.log.WarnContext(ctx, "could not keep a picture", "error", err)

		return nil
	}

	return data
}

// lookAtNew has the model describe the pictures that nobody did. That is no part of
// write, because the next message waits for it.
func (j *journal) lookAtNew(ctx context.Context, _ messaging.Transport, now time.Time) error {
	return j.lookAt(ctx, now, `ORDER BY number LIMIT ?`, photosAtOnce)
}

// lookAtAfter does so now for the last ones of chat since the message with the number,
// because someone is about to read them.
func (j *journal) lookAtAfter(ctx context.Context, chat messaging.Address, number int64, now time.Time) error {
	return j.lookAt(ctx, now, `AND chat = ? AND number > ? ORDER BY number DESC LIMIT ?`, chat, number, photosAtOnce)
}

// lookAt does so for those that the end of a query picks.
func (j *journal) lookAt(ctx context.Context, now time.Time, which string, args ...any) error {
	type photo struct {
		number, looks int64
		text          string
		data          []byte
	}

	unseen, err := module.Read(ctx, j.database, func(rows *sql.Rows) (photo, error) {
		var one photo

		err := rows.Scan(&one.number, &one.looks, &one.text, &one.data)

		return one, err
	}, `
SELECT number, looks, text, picture FROM yunta_journal
WHERE picture IS NOT NULL AND note = '' AND looks < ? `+which, append([]any{maxLooks}, args...)...)
	if err != nil {
		return err
	}

	for index := range unseen {
		one := &unseen[index]

		// First, so that a picture that always fails is not looked at without end.
		isClaimed, err := module.Change(ctx, j.database,
			`UPDATE yunta_journal SET looks = looks + 1 WHERE number = ? AND looks = ?`, one.number, one.looks)
		if err != nil {
			return err
		}

		if !isClaimed {
			continue
		}

		err = j.describe(ctx, one.number, one.text, one.data, now)
		if err != nil {
			j.log.WarnContext(ctx, "could not look at a picture", "error", err)
		}
	}

	return nil
}

func (j *journal) describe(ctx context.Context, number int64, text string, data []byte, now time.Time) error {
	picture, err := ai.NewPicture(data)
	if err != nil {
		return fmt.Errorf("open a picture: %w", err)
	}

	about := "The picture came without words."
	if text != "" {
		about = "The words with the picture: " + text
	}

	wrote := j.ask(ctx, forPhotos, ai.Order{Rules: photoRules, Text: about, Picture: picture, MaxTokens: photoTokens}, now)
	if wrote.Err != nil {
		return wrote.Err
	}

	_, err = j.database.ExecContext(ctx, `UPDATE yunta_journal SET note = ? WHERE number = ?`,
		firstOf(wrote.Text, maxNote), number)
	if err != nil {
		return fmt.Errorf("keep what is in a picture: %w", err)
	}

	return nil
}

// ask has the model write a text about what the journal holds, and counts it.
func (j *journal) ask(ctx context.Context, kind string, order ai.Order, now time.Time) ai.Done {
	wrote := j.model.Write(ctx, order)
	if wrote.Usage != (ai.Usage{}) {
		j.usage.count(ctx, &spent{Usage: wrote.Usage, kind: kind, model: j.modelName}, now)
	}

	return wrote
}

// after is what was written in chat since the message with the number, up to the
// last most, oldest first.
func (j *journal) after(ctx context.Context, chat messaging.Address, number int64, most int) ([]entry, error) {
	return module.Read(ctx, j.database, func(rows *sql.Rows) (entry, error) {
		var (
			one     entry
			seconds int64
		)

		err := rows.Scan(&one.number, &one.community, &one.name, &one.isForBot, &one.kind, &one.text, &one.note,
			&one.hasPicture, &seconds)
		one.at = time.Unix(seconds, 0)

		return one, err
	}, `
SELECT number, community, name, for_bot, kind, text, note, has_picture, at FROM (
    SELECT number, community, name, for_bot, kind, text, note, picture IS NOT NULL AS has_picture, at FROM yunta_journal
    WHERE chat = ? AND number > ? ORDER BY number DESC LIMIT ?
) ORDER BY number`, chat, number, most)
}

// asSaid orders messages as people saw them. The bot can keep its answer before the
// question, because it reads along beside answering. Both have the same time.
func asSaid(written []entry) []entry {
	return slices.SortedStableFunc(slices.Values(written), func(one, other entry) int {
		return cmp.Or(one.at.Compare(other.at), cmp.Compare(one.turn(), other.turn()))
	})
}

// turn is 1 for what the bot said, and 0 for the others.
func (e *entry) turn() int {
	if e.isForBot && e.name == ownName {
		return 1
	}

	return 0
}

// amongThemselves is how many messages people wrote to each other in chat since the
// one with the number, and when the last of them was.
func (j *journal) amongThemselves(ctx context.Context, chat messaging.Address, number int64) (int, time.Time, error) {
	var (
		count  int
		newest int64
	)

	err := j.database.QueryRowContext(ctx, `
SELECT count(*), coalesce(max(at), 0) FROM yunta_journal WHERE chat = ? AND number > ? AND NOT for_bot`,
		chat, number).Scan(&count, &newest)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("count what people wrote: %w", err)
	}

	return count, time.Unix(newest, 0), nil
}

// before is the number of the last message of chat that is older than at, or 0.
func (j *journal) before(ctx context.Context, chat messaging.Address, at time.Time) (int64, error) {
	var number int64

	err := j.database.QueryRowContext(ctx, `SELECT coalesce(max(number), 0) FROM yunta_journal WHERE chat = ? AND at < ?`,
		chat, at.Unix()).Scan(&number)
	if err != nil {
		return 0, fmt.Errorf("look for a message: %w", err)
	}

	return number, nil
}

func (j *journal) count(ctx context.Context, chat messaging.Address) (int, error) {
	var count int

	err := j.database.QueryRowContext(ctx, `SELECT count(*) FROM yunta_journal WHERE chat = ?`, chat).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count the messages of a chat: %w", err)
	}

	return count, nil
}

// picture is nil when the message is gone.
func (j *journal) picture(ctx context.Context, number int64) ([]byte, error) {
	var data []byte

	err := j.database.QueryRowContext(ctx, `SELECT picture FROM yunta_journal WHERE number = ?`, number).Scan(&data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read a picture: %w", err)
	}

	return data, nil
}

func (j *journal) prune(ctx context.Context, _ messaging.Transport, now time.Time) error {
	_, err := j.database.ExecContext(ctx, `DELETE FROM yunta_journal WHERE at < ?`, now.AddDate(0, 0, -keepDays).Unix())
	if err != nil {
		return fmt.Errorf("forget old messages: %w", err)
	}

	return nil
}

func deleteJournal(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM yunta_journal WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete the messages of a chat: %w", err)
	}

	return nil
}
