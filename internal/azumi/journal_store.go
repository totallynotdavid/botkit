package azumi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/risinghq/botkit/internal/azumi/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// journalStore is the only one that reads and writes the messages of the journal.
type journalStore struct{ tables *tables.Store }

// jotted is a message to keep.
type jotted struct {
	chat, community      messaging.Address
	id, name, kind, text string
	isForBot             bool
	picture              []byte
	at                   time.Time
}

// add leaves a message that is there already as it is.
func (s journalStore) add(ctx context.Context, one *jotted) error {
	err := s.tables.AddMessage(ctx, tables.AddMessageParams{
		Chat: one.chat, Community: one.community, ID: one.id, Name: one.name, ForBot: one.isForBot, Kind: one.kind,
		Text: one.text, Picture: one.picture, At: one.at.Unix(),
	})
	if err != nil {
		return fmt.Errorf("keep a message: %w", err)
	}

	return nil
}

// photo is a picture that nobody described yet.
type photo struct {
	number, looks int64
	text          string
	data          []byte
}

// unseen lists the oldest photos of all chats.
func (s journalStore) unseen(ctx context.Context, most int) ([]photo, error) {
	rows, err := s.tables.UnseenPhotos(ctx, tables.UnseenPhotosParams{Looks: maxLooks, Most: int64(most)})

	return each(rows, func(row *tables.UnseenPhotosRow) photo {
		return photo{number: row.Number, looks: row.Looks, text: row.Text, data: row.Picture}
	}), err
}

// unseenAfter lists the last photos of chat since the message with the number.
func (s journalStore) unseenAfter(ctx context.Context, chat messaging.Address, number int64, most int) ([]photo, error) {
	rows, err := s.tables.UnseenPhotosAfter(ctx, tables.UnseenPhotosAfterParams{
		Looks: maxLooks, Chat: chat, Number: number, Most: int64(most),
	})

	return each(rows, func(row *tables.UnseenPhotosAfterRow) photo {
		return photo{number: row.Number, looks: row.Looks, text: row.Text, data: row.Picture}
	}), err
}

// claim counts a look at a photo. It reports false when another look was faster.
func (s journalStore) claim(ctx context.Context, one *photo) (bool, error) {
	return changed(s.tables.LookAtPhoto(ctx, tables.LookAtPhotoParams{Number: one.number, Looks: one.looks}))
}

func (s journalStore) annotate(ctx context.Context, number int64, note string) error {
	err := s.tables.DescribePhoto(ctx, tables.DescribePhotoParams{Note: note, Number: number})
	if err != nil {
		return fmt.Errorf("keep what is in a picture: %w", err)
	}

	return nil
}

// after is what was written in chat since the message with the number, up to the
// last most, oldest first.
func (s journalStore) after(ctx context.Context, chat messaging.Address, number int64, most int) ([]entry, error) {
	rows, err := s.tables.MessagesAfter(ctx, tables.MessagesAfterParams{Chat: chat, Number: number, Most: int64(most)})
	if err != nil {
		return nil, fmt.Errorf("read what was written: %w", err)
	}

	slices.Reverse(rows)

	return each(rows, func(row *tables.MessagesAfterRow) entry {
		return entry{
			number: row.Number, community: row.Community, name: row.Name, isForBot: row.ForBot, kind: row.Kind, text: row.Text,
			note: row.Note, hasPicture: row.HasPicture, at: time.Unix(row.At, 0),
		}
	}), nil
}

// amongThemselves is how many messages people wrote to each other in chat since the
// one with the number, and when the last of them was.
func (s journalStore) amongThemselves(ctx context.Context, chat messaging.Address, number int64) (int, time.Time, error) {
	talk, err := s.tables.TalkAfter(ctx, tables.TalkAfterParams{Chat: chat, Number: number})
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("count what people wrote: %w", err)
	}

	return int(talk.Messages), time.Unix(talk.Newest, 0), nil
}

// before is the number of the last message of chat that is older than at, or 0.
func (s journalStore) before(ctx context.Context, chat messaging.Address, at time.Time) (int64, error) {
	number, err := s.tables.LastMessageBefore(ctx, tables.LastMessageBeforeParams{Chat: chat, Before: at.Unix()})
	if err != nil {
		return 0, fmt.Errorf("look for a message: %w", err)
	}

	return number, nil
}

func (s journalStore) count(ctx context.Context, chat messaging.Address) (int, error) {
	count, err := s.tables.CountMessages(ctx, chat)
	if err != nil {
		return 0, fmt.Errorf("count the messages of a chat: %w", err)
	}

	return int(count), nil
}

// picture is nil when the message is gone.
func (s journalStore) picture(ctx context.Context, number int64) ([]byte, error) {
	data, err := s.tables.PictureOf(ctx, number)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read a picture: %w", err)
	}

	return data, nil
}

func (s journalStore) deleteBefore(ctx context.Context, at time.Time) error {
	err := s.tables.RemoveMessagesBefore(ctx, at.Unix())
	if err != nil {
		return fmt.Errorf("forget old messages: %w", err)
	}

	return nil
}

func moveJournal(ctx context.Context, change *sql.Tx, move module.Move) error {
	err := tables.New(change).MoveMessages(ctx, tables.MoveMessagesParams{
		Target: move.To, Source: move.From, Chat: move.Chat,
	})
	if err != nil {
		return fmt.Errorf("move the messages of a chat: %w", err)
	}

	return nil
}

func deleteJournal(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	err := tables.New(change).RemoveMessagesOf(ctx, chat)
	if err != nil {
		return fmt.Errorf("delete the messages of a chat: %w", err)
	}

	return nil
}
