package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/features/assistant/internal/tables"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	daily  = "daily"
	weekly = "weekly"
	off    = "off"

	// digestHour is when a digest is written, in the timezone of the chat.
	digestHour = 7
	// digestEvery is how often to look for a digest to order or to post.
	digestEvery = 5 * time.Minute
	// fewest is how many messages make a digest. Fewer wait for the next one.
	fewest = 10
	// keepHeard is how long a message waits for a digest.
	keepHeard = 14 * 24 * time.Hour
	// digestRetry is when to try again after the API took no batch.
	digestRetry = time.Hour
	// lostBatch is when to give up on a batch. The API ends each one in a day.
	lostBatch = 48 * time.Hour
	// maxDigests bounds what one batch holds. The next run takes the others.
	maxDigests = 100

	digestEnded = "There is no digest here any more, and I deleted the messages that I kept for it."
)

type digests struct {
	store    *tables.Store
	zones    zones
	spending spending
	model    ai.Model
	log      *slog.Logger
}

// errLost is the error of a digest whose cost nobody learns.
var errLost = errors.New("the API lost it")

// order asks for the digest of a chat. hold is the money set aside for it, and
// names it in the batch.
type order struct {
	ai.Order

	chat messaging.Address
	hold int64
	upto int64
}

func orderID(hold int64) string { return strconv.FormatInt(hold, 10) }

// digestAfter is the first morning after now, or the first Monday one for a
// weekly digest.
func digestAfter(now time.Time, zone *time.Location, days int) time.Time {
	today := now.In(zone)

	for day := today.Day(); ; day++ {
		next := time.Date(today.Year(), today.Month(), day, digestHour, 0, 0, 0, zone)
		if next.After(now) && (days == 1 || next.Weekday() == time.Monday) {
			return next
		}
	}
}

// digestOften says how often a digest comes that has so many days between two.
func digestOften(days int) string {
	if days == 1 {
		return "every day"
	}

	return "every Monday"
}

func (d digests) command() module.Command {
	return module.Command{
		Name:        "digest",
		Description: "Post a summary of this chat every morning or every Monday",
		Usage:       "digest [daily|weekly|off]",
		Examples:    []string{"digest daily", "digest off"},
		Params:      []messaging.Param{{Name: "every", Description: "How often", Choices: []string{daily, weekly, off}}},
		Run:         d.choose,
	}
}

func (d digests) choose(ctx context.Context, req module.Request) error {
	if req.Args == "" {
		return d.show(ctx, req)
	}

	err := req.Authorize(ctx, messaging.ManageCommunity, "")
	if err != nil {
		return err
	}

	switch strings.ToLower(req.Args) {
	case daily:
		return d.start(ctx, req, everyDay)
	case weekly:
		return d.start(ctx, req, everyWeek)
	case off:
		return d.stop(ctx, req)
	default:
		return req.Incomplete()
	}
}

func (d digests) show(ctx context.Context, req module.Request) error {
	wanted, err := d.store.DigestOf(ctx, req.Message.Chat)
	if errors.Is(err, sql.ErrNoRows) {
		return req.Reply(ctx, "This chat has no digest. `%sdigest daily` or `%sdigest weekly` starts one.", req.Prefix, req.Prefix)
	}

	if err != nil {
		return fmt.Errorf("read the digest of a chat: %w", err)
	}

	return req.Reply(ctx, "I post a digest here %s. `%sdigest off` ends it.", digestOften(wanted.Days), req.Prefix)
}

func (d digests) start(ctx context.Context, req module.Request, every string) error {
	zone, err := d.zones.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if zone == nil {
		return messaging.Refuse(zoneUnknown)
	}

	days := daysOf(every)

	err = d.store.SetDigest(ctx, tables.SetDigestParams{
		Chat: req.Message.Chat, Community: req.Message.Community, Days: days,
		NextAt: digestAfter(req.Message.Time, zone, days).Unix(),
	})
	if err != nil {
		return err
	}

	return req.Reply(ctx, "I will post a digest here %s after %02d:00 (%s), when there is enough to tell.\n"+
		"From now on I keep the messages of this chat until they are in a digest, for up to %d days, and Claude reads them to write it. "+
		"`%sdigest off` ends this and deletes them.",
		digestOften(days), digestHour, zone, int(keepHeard.Hours())/24, req.Prefix) //nolint:mnd // the hours of a day.
}

func (d digests) stop(ctx context.Context, req module.Request) error {
	err := d.end(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	return req.Reply(ctx, digestEnded)
}

// end stops the digest of chat, and deletes the messages kept for it.
func (d digests) end(ctx context.Context, chat messaging.Address) error {
	return d.store.Together(ctx, func(change *tables.Queries) error { return dropDigest(ctx, change, chat) })
}

func dropDigest(ctx context.Context, change *tables.Queries, chat messaging.Address) error {
	return errors.Join(change.RemoveDigest(ctx, chat), change.ForgetHeardIn(ctx, chat), change.AbandonBatch(ctx, chat))
}

// hear keeps msg when its chat has a digest.
func (d digests) hear(ctx context.Context, msg messaging.Overheard) error {
	text := said(msg.Message)
	if !msg.Group || text == "" {
		return nil
	}

	return d.store.Hear(ctx, tables.HearParams{
		Chat: msg.Chat, Person: msg.User, Name: msg.PushName, Text: text, At: msg.Time.Unix(),
	})
}

// run posts the digests that are written and orders those that are due. They go
// to the API in a batch, which costs half and is usually done within an hour.
func (d digests) run(ctx context.Context, transport messaging.Transport, now time.Time) error {
	return errors.Join(d.collect(ctx, transport, now), d.order(ctx, now))
}

func (d digests) order(ctx context.Context, now time.Time) error {
	due, err := d.store.DueDigests(ctx, tables.DueDigestsParams{Now: now.Unix(), Most: maxDigests})
	if err != nil {
		return err
	}

	var (
		orders   []order
		texts    []ai.Order
		failures []error
	)

	for _, one := range due {
		made, err := d.prepare(ctx, one, now)
		if err != nil {
			failures = append(failures, fmt.Errorf("prepare the digest of %s: %w", one.Chat, err))
		} else if made.Text != "" {
			orders = append(orders, made)
			texts = append(texts, made.Order)
		}
	}

	if len(orders) == 0 {
		return errors.Join(failures...)
	}

	batch, err := d.model.Order(ctx, texts)
	if err != nil {
		return errors.Join(append(failures, err, d.postpone(ctx, orders, now.Add(digestRetry)))...)
	}

	for index := range orders {
		made := &orders[index]
		failures = append(failures, d.store.AddBatch(ctx, tables.AddBatchParams{
			Chat: made.chat, Batch: batch, Hold: made.hold, Upto: made.upto, At: now.Unix(),
		}))
	}

	return errors.Join(failures...)
}

// prepare plans the next digest and returns the order for this one. The order
// has no text when there is too little to tell or no money for it.
func (d digests) prepare(ctx context.Context, due tables.Digest, now time.Time) (order, error) {
	zone, err := d.zones.of(ctx, due.Chat)
	if err != nil {
		return order{}, err
	}

	if zone == nil {
		zone = time.UTC
	}

	err = d.store.PlanDigest(ctx, tables.PlanDigestParams{NextAt: digestAfter(now, zone, due.Days).Unix(), Chat: due.Chat})
	if err != nil {
		return order{}, err
	}

	heard, err := d.heard(ctx, due.Chat)
	if err != nil || len(heard.lines) < fewest {
		return order{}, err
	}

	made := order{
		chat: due.Chat, upto: heard.lines[0].id,
		Order: ai.Order{Rules: digestInstructions, Text: heard.tell(zone), MaxTokens: digestTokens},
	}

	// The chat stands for the person, so no digest counts against someone.
	allowed, err := d.spending.reserve(ctx, messaging.Message{
		Chat: due.Chat, User: due.Chat, Community: due.Community, Group: true, Time: now,
	}, d.model.HoldOrder(made.Order))
	if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
		d.log.InfoContext(ctx, "no money for a digest", "chat", due.Chat, "reason", refusal.Text)

		return order{}, nil
	}

	made.hold, made.ID = allowed.hold, orderID(allowed.hold)

	return made, err
}

func (d digests) heard(ctx context.Context, chat messaging.Address) (transcript, error) {
	kept, err := d.store.HeardIn(ctx, chat)
	if err != nil {
		return transcript{}, fmt.Errorf("read the messages of a chat: %w", err)
	}

	var (
		found transcript
		size  int
	)

	for index := range kept {
		one := &kept[index]

		size += len(one.Name) + len(one.Text)
		if size > maxTranscript {
			found.cut = true

			break
		}

		found.lines = append(found.lines, line{
			id: one.ID, person: one.Person, name: one.Name, text: one.Text, at: time.Unix(one.At, 0),
		})
	}

	return found, nil
}

// postpone gives back what the orders set aside and tries them again at next.
func (d digests) postpone(ctx context.Context, orders []order, next time.Time) error {
	failures := make([]error, 0, 2*len(orders)) //nolint:mnd // the two changes below.

	for index := range orders {
		made := &orders[index]
		failures = append(failures,
			d.store.HurryDigest(ctx, tables.HurryDigestParams{NextAt: next.Unix(), Chat: made.chat}),
			d.spending.settle(ctx, made.hold, 0))
	}

	return errors.Join(failures...)
}

func (d digests) collect(ctx context.Context, transport messaging.Transport, now time.Time) error {
	pending, err := d.store.AllBatches(ctx)
	if err != nil {
		return fmt.Errorf("read the batches: %w", err)
	}

	batches := map[string][]tables.Batch{}
	for _, one := range pending {
		batches[one.Batch] = append(batches[one.Batch], one)
	}

	failures := make([]error, 0, len(batches))
	for batch, waiting := range batches {
		failures = append(failures, d.collectBatch(ctx, transport, batch, waiting, now))
	}

	return errors.Join(failures...)
}

func (d digests) collectBatch(
	ctx context.Context, transport messaging.Transport, batch string, waiting []tables.Batch, now time.Time,
) error {
	results, err := d.model.Collect(ctx, batch)

	lost := err != nil && now.Sub(time.Unix(waiting[0].At, 0)) > lostBatch
	if results == nil && !lost {
		return err
	}

	failures := []error{err}

	for _, one := range waiting {
		result, found := results[orderID(one.Hold)]
		if !found {
			result.Err = errLost
		}

		err := d.finish(ctx, transport, one, result)
		if err != nil {
			failures = append(failures, fmt.Errorf("digest of %s: %w", one.Chat, err))
		}
	}

	if !lost {
		// The API would keep the messages of the chats for a month.
		failures = append(failures, d.model.Discard(ctx, batch))
	}

	return errors.Join(failures...)
}

// finish posts a digest. The messages of one that failed wait for the next.
func (d digests) finish(ctx context.Context, transport messaging.Transport, one tables.Batch, result ai.Done) error {
	taken, err := d.store.TakeBatch(ctx, tables.TakeBatchParams{Chat: one.Chat, Batch: one.Batch})
	if err != nil || taken == 0 {
		return err
	}

	// What was set aside for a lost one stays.
	if !errors.Is(result.Err, errLost) {
		err = d.spending.settle(ctx, one.Hold, result.Usage.Cost)
		if err != nil {
			return err
		}
	}

	d.log.InfoContext(ctx, "wrote a digest", "chat", one.Chat, "dollars", result.Usage.Cost.String(),
		"input", result.Usage.Input, "output", result.Usage.Output, "answered", result.Err == nil)

	if result.Err != nil || one.Upto == 0 {
		return result.Err
	}

	err = d.post(ctx, transport, one.Chat, result.Text)
	if err != nil {
		return err
	}

	return d.store.ForgetHeardUpTo(ctx, tables.ForgetHeardUpToParams{Chat: one.Chat, ID: one.Upto})
}

// post sends a digest to its chat, unless the model found nothing worth telling.
func (d digests) post(ctx context.Context, transport messaging.Transport, chat messaging.Address, text string) error {
	if strings.Trim(text, "*. ") == nothing {
		return nil
	}

	text, err := d.unping(ctx, chat, text)
	if err != nil {
		return err
	}

	_, err = transport.SendText(ctx, chat, "📰 "+text)
	if err != nil {
		return fmt.Errorf("post it: %w", err)
	}

	return nil
}

// unping makes sure that a digest calls nobody, whatever the model wrote.
func (d digests) unping(ctx context.Context, chat messaging.Address, text string) (string, error) {
	heard, err := d.heard(ctx, chat)
	if err != nil {
		return "", err
	}

	return heard.names().replace(text), nil
}
