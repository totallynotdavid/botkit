package azumi

import (
	"cmp"
	"context"
	"crypto/rand"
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
	ownName = "Azumi"

	photoRules = `You describe pictures of a chat for someone who reads the chat later without them. Write one sentence and nothing else, in the language of the words that came with the picture, if any.
Lead with what carries information: what a screenshot, a document or a poster says, with its names, dates and amounts. Otherwise say who or what is there.`
)

// journal is what people wrote in the chats that a feature reads along in, whether or
// not they tagged the bot. Its store answers what was written.
type journal struct {
	journalStore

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
		Overhear: j.write, Knows: j.known, OnMove: moveJournal, OnDelete: deleteJournal,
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

	return j.add(ctx, &jotted{
		chat: heard.Chat, community: heard.Community, id: heard.ID, name: module.Preview(heard.PushName),
		isForBot: heard.ForBot(), kind: kind, text: firstOf(heard.Text, maxEntry),
		picture: j.pictureWith(ctx, heard), at: heard.Time,
	})
}

// answered keeps what the bot said in the chat of msg, so that who reads the chat
// later sees what people were told.
func (j *journal) answered(ctx context.Context, msg messaging.Message, text string) error {
	isRead, err := j.isRead(ctx, msg.Chat)
	if err != nil || !isRead || text == "" {
		return err
	}

	return j.add(ctx, &jotted{
		chat: msg.Chat, community: msg.Community, id: "own:" + rand.Text(), name: ownName,
		isForBot: true, text: firstOf(text, maxEntry), at: msg.Time,
	})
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
	unseen, err := j.unseen(ctx, photosAtOnce)
	if err != nil {
		return err
	}

	return j.lookAt(ctx, unseen, now)
}

// lookAtAfter does so now for the last ones of chat since the message with the number,
// because someone is about to read them.
func (j *journal) lookAtAfter(ctx context.Context, chat messaging.Address, number int64, now time.Time) error {
	unseen, err := j.unseenAfter(ctx, chat, number, photosAtOnce)
	if err != nil {
		return err
	}

	return j.lookAt(ctx, unseen, now)
}

func (j *journal) lookAt(ctx context.Context, unseen []photo, now time.Time) error {
	for index := range unseen {
		one := &unseen[index]

		// First, so that a picture that always fails is not looked at without end.
		isClaimed, err := j.claim(ctx, one)
		if err != nil {
			return err
		}

		if !isClaimed {
			continue
		}

		err = j.describe(ctx, one, now)
		if err != nil {
			j.log.WarnContext(ctx, "could not look at a picture", "error", err)
		}
	}

	return nil
}

func (j *journal) describe(ctx context.Context, one *photo, now time.Time) error {
	picture, err := ai.NewPicture(one.data)
	if err != nil {
		return fmt.Errorf("open a picture: %w", err)
	}

	about := "The picture came without words."
	if one.text != "" {
		about = "The words with the picture: " + one.text
	}

	wrote := j.ask(ctx, forPhotos, ai.Order{Rules: photoRules, Text: about, Picture: picture, MaxTokens: photoTokens}, now)
	if wrote.Err != nil {
		return wrote.Err
	}

	return j.annotate(ctx, one.number, firstOf(wrote.Text, maxNote))
}

// ask has the model write a text about what the journal holds, and counts it.
func (j *journal) ask(ctx context.Context, kind string, order ai.Order, now time.Time) ai.Done {
	wrote := j.model.Write(ctx, order)
	if wrote.Usage != (ai.Usage{}) {
		j.usage.count(ctx, &spent{Usage: wrote.Usage, kind: kind, model: j.modelName}, now)
	}

	return wrote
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

func (j *journal) prune(ctx context.Context, _ messaging.Transport, now time.Time) error {
	return j.deleteBefore(ctx, now.AddDate(0, 0, -keepDays))
}
