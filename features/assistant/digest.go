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

// A message is heard until it is in a digest. A row of assistant_batches is a
// digest that the model is writing: hold is what assistant_spending set aside for
// it, and upto the last message in it, or 0 when nobody wants it any more. Times
// are Unix seconds.
const digestsSchema = `
CREATE TABLE IF NOT EXISTS assistant_digests (
    chat TEXT PRIMARY KEY,
    community TEXT NOT NULL,
    days INTEGER NOT NULL,
    next_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS assistant_heard (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat TEXT NOT NULL,
    person TEXT NOT NULL,
    name TEXT NOT NULL,
    text TEXT NOT NULL,
    at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS assistant_heard_chat ON assistant_heard (chat, id);
CREATE TABLE IF NOT EXISTS assistant_batches (
    chat TEXT PRIMARY KEY,
    batch TEXT NOT NULL,
    hold INTEGER NOT NULL,
    upto INTEGER NOT NULL,
    at INTEGER NOT NULL
);
`

type digests struct {
	database *sql.DB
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

// digest is one that a chat wants every so many days.
type digest struct {
	chat, community messaging.Address
	days            int
}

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

func (d digest) String() string {
	if d.days == 1 {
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
	var wanted digest

	err := d.database.QueryRowContext(ctx, `SELECT days FROM assistant_digests WHERE chat = ?`, req.Message.Chat).
		Scan(&wanted.days)
	if errors.Is(err, sql.ErrNoRows) {
		return req.Reply(ctx, "This chat has no digest. `%sdigest daily` or `%sdigest weekly` starts one.", req.Prefix, req.Prefix)
	}

	if err != nil {
		return fmt.Errorf("read the digest of a chat: %w", err)
	}

	return req.Reply(ctx, "I post a digest here %s. `%sdigest off` ends it.", wanted, req.Prefix)
}

func (d digests) start(ctx context.Context, req module.Request, every string) error {
	zone, err := d.zones.of(ctx, req.Message.Chat)
	if err != nil {
		return err
	}

	if zone == nil {
		return messaging.Refuse(zoneUnknown)
	}

	wanted := digest{}
	wanted.days = daysOf(every)

	_, err = module.Change(ctx, d.database,
		`INSERT OR REPLACE INTO assistant_digests (chat, community, days, next_at) VALUES (?, ?, ?, ?)`,
		req.Message.Chat, req.Message.Community, wanted.days, digestAfter(req.Message.Time, zone, wanted.days).Unix())
	if err != nil {
		return err
	}

	return req.Reply(ctx, "I will post a digest here %s after %02d:00 (%s), when there is enough to tell.\n"+
		"From now on I keep the messages of this chat until they are in a digest, for up to %d days, and Claude reads them to write it. "+
		"`%sdigest off` ends this and deletes them.",
		wanted, digestHour, zone, int(keepHeard.Hours())/24, req.Prefix) //nolint:mnd // the hours of a day.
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
	change, err := d.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer change.Rollback() //nolint:errcheck // it does nothing after the commit.

	err = dropDigest(ctx, change, chat)
	if err != nil {
		return err
	}

	err = change.Commit()
	if err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// dropDigest leaves the row of a digest that the model is writing, because its
// cost is still to come.
func dropDigest(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	for _, query := range []string{
		`DELETE FROM assistant_digests WHERE chat = ?`,
		`DELETE FROM assistant_heard WHERE chat = ?`,
		`UPDATE assistant_batches SET upto = 0 WHERE chat = ?`,
	} {
		_, err := change.ExecContext(ctx, query, chat)
		if err != nil {
			return fmt.Errorf("drop the digest of a chat: %w", err)
		}
	}

	return nil
}

func moveDigest(ctx context.Context, change *sql.Tx, move module.Move) error {
	_, err := change.ExecContext(ctx,
		`UPDATE assistant_digests SET community = :target WHERE community = :source AND chat = :chat`, move.Args()...)
	if err != nil {
		return fmt.Errorf("move the digest of a chat: %w", err)
	}

	return nil
}

// hear keeps msg when its chat has a digest.
func (d digests) hear(ctx context.Context, msg messaging.Overheard) error {
	text := said(msg.Message)
	if !msg.Group || text == "" {
		return nil
	}

	_, err := module.Change(ctx, d.database, `
INSERT INTO assistant_heard (chat, person, name, text, at)
SELECT ?1, ?2, ?3, ?4, ?5 WHERE EXISTS (SELECT 1 FROM assistant_digests WHERE chat = ?1)`,
		msg.Chat, msg.User, msg.PushName, text, msg.Time.Unix())

	return err
}

func (d digests) forget(ctx context.Context, before time.Time) error {
	_, err := module.Change(ctx, d.database, `DELETE FROM assistant_heard WHERE at < ?`, before.Unix())

	return err
}

// run posts the digests that are written and orders those that are due. They go
// to the API in a batch, which costs half and is usually done within an hour.
func (d digests) run(ctx context.Context, transport messaging.Transport, now time.Time) error {
	return errors.Join(d.collect(ctx, transport, now), d.order(ctx, now))
}

func (d digests) order(ctx context.Context, now time.Time) error {
	due, err := d.due(ctx, now)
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
			failures = append(failures, fmt.Errorf("prepare the digest of %s: %w", one.chat, err))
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
		_, err := module.Change(ctx, d.database,
			`INSERT INTO assistant_batches (chat, batch, hold, upto, at) VALUES (?, ?, ?, ?, ?)`,
			made.chat, batch, made.hold, made.upto, now.Unix())
		failures = append(failures, err)
	}

	return errors.Join(failures...)
}

func (d digests) due(ctx context.Context, now time.Time) ([]digest, error) {
	rows, err := d.database.QueryContext(ctx, `
SELECT chat, community, days FROM assistant_digests
WHERE next_at <= ? AND chat NOT IN (SELECT chat FROM assistant_batches) ORDER BY next_at LIMIT ?`, now.Unix(), maxDigests)
	if err != nil {
		return nil, fmt.Errorf("read the digests: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var found []digest

	for rows.Next() {
		var one digest

		err := rows.Scan(&one.chat, &one.community, &one.days)
		if err != nil {
			return nil, fmt.Errorf("read a digest: %w", err)
		}

		found = append(found, one)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the digests: %w", err)
	}

	return found, nil
}

// prepare plans the next digest and returns the order for this one. The order
// has no text when there is too little to tell or no money for it.
func (d digests) prepare(ctx context.Context, due digest, now time.Time) (order, error) {
	zone, err := d.zones.of(ctx, due.chat)
	if err != nil {
		return order{}, err
	}

	if zone == nil {
		zone = time.UTC
	}

	_, err = module.Change(ctx, d.database, `UPDATE assistant_digests SET next_at = ? WHERE chat = ?`,
		digestAfter(now, zone, due.days).Unix(), due.chat)
	if err != nil {
		return order{}, err
	}

	heard, err := d.heard(ctx, due.chat)
	if err != nil || len(heard.lines) < fewest {
		return order{}, err
	}

	made := order{
		chat: due.chat, upto: heard.lines[0].id,
		Order: ai.Order{Rules: digestInstructions, Text: heard.tell(zone), MaxTokens: digestTokens},
	}

	// The chat stands for the person, so no digest counts against someone.
	allowed, err := d.spending.reserve(ctx, messaging.Message{
		Chat: due.chat, User: due.chat, Community: due.community, Group: true, Time: now,
	}, d.model.HoldOrder(made.Order))
	if refusal, ok := errors.AsType[*messaging.RefusalError](err); ok {
		d.log.InfoContext(ctx, "no money for a digest", "chat", due.chat, "reason", refusal.Text)

		return order{}, nil
	}

	made.hold, made.ID = allowed.hold, orderID(allowed.hold)

	return made, err
}

func (d digests) heard(ctx context.Context, chat messaging.Address) (transcript, error) {
	rows, err := d.database.QueryContext(ctx,
		`SELECT id, person, name, text, at FROM assistant_heard WHERE chat = ? ORDER BY id DESC`, chat)
	if err != nil {
		return transcript{}, fmt.Errorf("read the messages of a chat: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	var (
		found transcript
		size  int
	)

	for rows.Next() {
		var (
			one     line
			seconds int64
		)

		err := rows.Scan(&one.id, &one.person, &one.name, &one.text, &seconds)
		if err != nil {
			return transcript{}, fmt.Errorf("read a message of a chat: %w", err)
		}

		one.at = time.Unix(seconds, 0)

		size += len(one.name) + len(one.text)
		if size > maxTranscript {
			found.cut = true

			break
		}

		found.lines = append(found.lines, one)
	}

	err = rows.Err()
	if err != nil {
		return transcript{}, fmt.Errorf("read the messages of a chat: %w", err)
	}

	return found, nil
}

// postpone gives back what the orders set aside and tries them again at next.
func (d digests) postpone(ctx context.Context, orders []order, next time.Time) error {
	failures := make([]error, 0, 2*len(orders)) //nolint:mnd // the two changes below.

	for index := range orders {
		made := &orders[index]
		_, err := module.Change(ctx, d.database, `UPDATE assistant_digests SET next_at = min(next_at, ?) WHERE chat = ?`,
			next.Unix(), made.chat)
		failures = append(failures, err, d.spending.settle(ctx, made.hold, 0))
	}

	return errors.Join(failures...)
}

// pending is a digest that the model was asked for.
type pending struct {
	chat  messaging.Address
	batch string
	hold  int64
	upto  int64
	at    time.Time
}

func (d digests) pending(ctx context.Context) (map[string][]pending, error) {
	rows, err := d.database.QueryContext(ctx, `SELECT chat, batch, hold, upto, at FROM assistant_batches`)
	if err != nil {
		return nil, fmt.Errorf("read the batches: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what went wrong.

	found := map[string][]pending{}

	for rows.Next() {
		var (
			one     pending
			seconds int64
		)

		err := rows.Scan(&one.chat, &one.batch, &one.hold, &one.upto, &seconds)
		if err != nil {
			return nil, fmt.Errorf("read a batch: %w", err)
		}

		one.at = time.Unix(seconds, 0)
		found[one.batch] = append(found[one.batch], one)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read the batches: %w", err)
	}

	return found, nil
}

func (d digests) collect(ctx context.Context, transport messaging.Transport, now time.Time) error {
	batches, err := d.pending(ctx)
	if err != nil {
		return err
	}

	failures := make([]error, 0, len(batches))
	for batch, waiting := range batches {
		failures = append(failures, d.collectBatch(ctx, transport, batch, waiting, now))
	}

	return errors.Join(failures...)
}

func (d digests) collectBatch(
	ctx context.Context, transport messaging.Transport, batch string, waiting []pending, now time.Time,
) error {
	results, err := d.model.Collect(ctx, batch)

	lost := err != nil && now.Sub(waiting[0].at) > lostBatch
	if results == nil && !lost {
		return err
	}

	failures := []error{err}

	for _, one := range waiting {
		result, found := results[orderID(one.hold)]
		if !found {
			result.Err = errLost
		}

		err := d.finish(ctx, transport, one, result)
		if err != nil {
			failures = append(failures, fmt.Errorf("digest of %s: %w", one.chat, err))
		}
	}

	if !lost {
		// The API would keep the messages of the chats for a month.
		failures = append(failures, d.model.Discard(ctx, batch))
	}

	return errors.Join(failures...)
}

// finish posts a digest. The messages of one that failed wait for the next.
func (d digests) finish(ctx context.Context, transport messaging.Transport, one pending, result ai.Done) error {
	taken, err := module.Change(ctx, d.database, `DELETE FROM assistant_batches WHERE chat = ? AND batch = ?`, one.chat, one.batch)
	if err != nil || !taken {
		return err
	}

	// What was set aside for a lost one stays.
	if !errors.Is(result.Err, errLost) {
		err = d.spending.settle(ctx, one.hold, result.Usage.Cost)
		if err != nil {
			return err
		}
	}

	d.log.InfoContext(ctx, "wrote a digest", "chat", one.chat, "dollars", result.Usage.Cost.String(),
		"input", result.Usage.Input, "output", result.Usage.Output, "answered", result.Err == nil)

	if result.Err != nil || one.upto == 0 {
		return result.Err
	}

	err = d.post(ctx, transport, one.chat, result.Text)
	if err != nil {
		return err
	}

	_, err = module.Change(ctx, d.database, `DELETE FROM assistant_heard WHERE chat = ? AND id <= ?`, one.chat, one.upto)

	return err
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
