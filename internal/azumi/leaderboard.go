package azumi

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/board"
	"github.com/risinghq/botkit/internal/unasked"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const (
	leaderboardFeature = "leaderboard"

	// keptCheers is how many last lines the model is told not to repeat.
	keptCheers  = 6
	cheerTokens = 2000
	cheerTime   = time.Minute

	leaderboardGuide = `The leaderboard:
- Your project takes part in a public vote. For any question about its votes, its position or who is ahead, call leaderboard, also when you called it a moment ago: the count moves.
- Begin with how many votes are missing to pass the next place, and who has it.
- Give the figures as the tool gives them. Do not calculate others.
- When someone wants to see the board, and not only to know how it stands, send a picture of its address with screenshot_page.`
)

// A row is a group that hears how the project stands. quiet_from and quiet_to are
// hours, and ends is when the bot stops. position, votes and gap are what it said the
// last time, where position 0 is never. told is how often it did on day. cheers has a
// line for each. Times are Unix seconds, and 0 is never.
const leaderboardSchema = `
CREATE TABLE IF NOT EXISTS azumi_leaderboard (
    chat TEXT PRIMARY KEY,
    is_on INTEGER NOT NULL,
    pattern TEXT NOT NULL,
    quiet_from INTEGER NOT NULL,
    quiet_to INTEGER NOT NULL,
    most INTEGER NOT NULL,
    only_news INTEGER NOT NULL,
    picture INTEGER NOT NULL,
    language TEXT NOT NULL,
    note TEXT NOT NULL,
    ends INTEGER NOT NULL,
    looked INTEGER NOT NULL,
    position INTEGER NOT NULL DEFAULT 0,
    votes INTEGER NOT NULL DEFAULT 0,
    gap INTEGER NOT NULL DEFAULT 0,
    day TEXT NOT NULL DEFAULT '',
    told INTEGER NOT NULL DEFAULT 0,
    sent INTEGER NOT NULL DEFAULT 0,
    cheers TEXT NOT NULL DEFAULT '',
    problem TEXT NOT NULL DEFAULT ''
);
`

var errHalfABoard = errors.New("set both AZUMI_BOARD_URL and AZUMI_BOARD_PROJECT, or neither")

// leaderboard says how the project of the operator stands in a public vote.
type leaderboard struct {
	database *sql.DB
	journal  *journal
	history  history
	pictures *pictures
	zone     *time.Location
	log      *slog.Logger

	board *board.Client
	// address is that of the page of the board, and voteAt that of the vote, or "".
	address, voteAt string
	// cutAfter is a CSS selector, below which a picture of the board ends.
	cutAfter string
}

// watch is a group that hears how the project stands.
type watch struct {
	unasked.Quiet

	chat               messaging.Address
	isOn               bool
	pattern            string
	most               int
	onlyNews, picture  bool
	language, note     string
	ends, looked, sent time.Time
	last               board.Mark
	day                string
	told               int
	cheers             []string
	problem            string
}

// newLeaderboard has no board when the operator set none.
func newLeaderboard(host module.Host) (*leaderboard, error) {
	made := &leaderboard{
		database: host.Database, log: host.Log,
		address:  host.Env.String("AZUMI_BOARD_URL", ""),
		voteAt:   host.Env.String("AZUMI_BOARD_VOTE_URL", ""),
		cutAfter: host.Env.String("AZUMI_BOARD_CUT_AFTER", ""),
	}
	project := host.Env.String("AZUMI_BOARD_PROJECT", "")

	if (made.address == "") != (project == "") {
		return nil, errHalfABoard
	}

	if project != "" {
		made.board = board.New(made.address, project)
	}

	return made, nil
}

func (l *leaderboard) modules() []module.Module {
	return []module.Module{{
		Needs: unmet(need{l.board != nil, "AZUMI_BOARD_URL and AZUMI_BOARD_PROJECT"}),
		Name:  leaderboardFeature, About: "Says how your project stands in a public vote, and tells the groups that your operator chose when that changes.",
		Guide: leaderboardGuide, Page: l.page(), OnDelete: deleteWatch,
		Jobs: []module.Job{{Name: "tell the standing", Every: everyMinute, Run: l.run}},
		Tools: []module.Tool{{
			Name: "leaderboard", Description: "Get the votes and the position of your project in the public vote, as they are now.",
			Place: module.InBoth, Unasked: true, Run: module.Takes(l.tell),
		}},
	}}
}

// tell gives the model every figure, so that it has nothing to calculate.
func (l *leaderboard) tell(ctx context.Context, req module.Request, _ struct{}) (string, error) {
	stands, err := l.board.Standing(ctx, req.Message.Time)
	if err != nil {
		return "", forgive(ctx, l.log, err,
			"The leaderboard cannot be read now. Say that you could not check it, and give no standing from memory.")
	}

	words := wordingIn(inEnglish)
	lines := []string{words.announce(&stands, l.zone)}

	if stands.Next != nil {
		lines = append(lines, fmt.Sprintf("%s would tie with %s.", words.count(stands.Next.Gap), words.names(stands.Next)))
	}

	lines = append(lines, words.count(stands.Total)+" went to all projects together.")

	if !stands.IsCurrent {
		lines = append(lines, "This count is NOT current. Say so with it.")
	}

	lines = append(lines, "These figures are right as they are. Give no other.", "The board is at "+l.address)

	if l.voteAt != "" {
		lines = append(lines, "People vote at "+l.voteAt)
	}

	return strings.Join(lines, "\n"), nil
}

// run tells the groups whose time has come, one after another.
func (l *leaderboard) run(ctx context.Context, transport messaging.Transport, now time.Time) error {
	watches, err := l.query(ctx, `WHERE is_on ORDER BY chat`)
	if err != nil {
		return err
	}

	for index := range watches {
		one := &watches[index]

		isDue, err := l.claim(ctx, one, now)
		if err != nil {
			return err
		}

		if !isDue || one.held(now.In(l.zone)) != "" {
			continue
		}

		err = l.announce(ctx, transport, one, now, false)
		if err != nil {
			return err
		}
	}

	return nil
}

// claim moves looked, also in the quiet hours. What came due in them is not told when
// they end.
func (l *leaderboard) claim(ctx context.Context, one *watch, now time.Time) (bool, error) {
	isDue, err := cameDue(one.pattern, one.looked, now.In(l.zone))
	if err != nil {
		return false, err
	}

	isClaimed, err := module.Change(ctx, l.database,
		`UPDATE azumi_leaderboard SET looked = ? WHERE chat = ? AND looked = ? AND is_on`, now.Unix(), one.chat, one.looked.Unix())

	return isDue && isClaimed, err
}

// held says why the bot tells the group nothing at now, on the clock of the chat. It
// is empty when it may.
func (w *watch) held(now time.Time) string {
	switch {
	case !w.isOn:
		return "Switched off"
	case w.hasEnded(now):
		return "Ended on " + w.lastDay(now.Location())
	case w.IsQuiet(now):
		return "Quiet from " + w.QuietHours()
	case w.toldOn(now) >= w.most:
		return fmt.Sprintf("Told %s today, which is the most", counted(w.most, "time"))
	default:
		return ""
	}
}

func (w *watch) hasEnded(now time.Time) bool { return w.ends.Unix() > 0 && !now.Before(w.ends) }

// lastDay is the day before ends, or "" without an end.
func (w *watch) lastDay(zone *time.Location) string {
	if w.ends.Unix() <= 0 {
		return ""
	}

	return w.ends.In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
}

func (w *watch) toldOn(now time.Time) int {
	if w.day != unasked.DayOf(now) {
		return 0
	}

	return w.told
}

// announce tells a group how the project stands. Unless someone asked for it now, it
// says nothing when the group has heard the same. A failure is kept for the page, and
// returned to who asked.
func (l *leaderboard) announce(
	ctx context.Context, transport messaging.Transport, one *watch, now time.Time, isAsked bool,
) error {
	err := l.send(ctx, transport, one, now, isAsked)
	if err == nil {
		return nil
	}

	l.log.ErrorContext(ctx, "could not tell the standing", "chat", one.chat, "error", err)

	kept := l.keepProblem(ctx, one.chat, firstOf(err.Error(), maxProblem))
	if isAsked {
		return errors.Join(messaging.Refuse("It did not work: %s", firstOf(err.Error(), maxProblem)), kept)
	}

	return kept
}

func (l *leaderboard) send(
	ctx context.Context, transport messaging.Transport, one *watch, now time.Time, isAsked bool,
) error {
	stands, err := l.board.Standing(ctx, now)
	if err != nil {
		return err
	}

	if !isAsked && one.onlyNews && one.last == stands.Mark() {
		return l.keepProblem(ctx, one.chat, "")
	}

	words := wordingIn(one.language)
	cheer := cmp.Or(l.writeCheer(ctx, one, &stands, now), words.cheer(stands.Situation(), one.cheers))

	err = l.post(ctx, transport, one, words.announce(&stands, l.zone)+"\n\n"+l.ending(words, cheer))
	if err != nil {
		return fmt.Errorf("tell the standing: %w", err)
	}

	return l.finish(ctx, one, &stands, cheer, now)
}

// ending has one link: two would have people choose.
func (l *leaderboard) ending(words *wording, cheer string) string {
	if l.voteAt != "" {
		return cheer + "\n" + words.voteHere + "\n" + l.voteAt
	}

	return cheer + "\n\n" + l.address
}

// writeCheer returns "" when the model wrote nothing that can be sent. The figures are
// the message, which must not fail for its last line.
func (l *leaderboard) writeCheer(ctx context.Context, one *watch, stands *board.Standing, now time.Time) string {
	past, err := l.history.of(ctx, one.chat)
	if err != nil {
		l.log.WarnContext(ctx, "could not read how the bot talks in a chat", "error", err)
	}

	thinking, cancel := context.WithTimeout(ctx, cheerTime)
	defer cancel()

	wrote := l.journal.ask(thinking, forCheers,
		cheerOrder(stands.Situation(), one.language, one.note, voiceOf(past), one.cheers), now)
	if wrote.Err != nil {
		l.log.WarnContext(ctx, "could not write the last line of a standing", "error", wrote.Err)

		return ""
	}

	return usableCheer(wrote.Text)
}

// post sends one message, under a picture of the board when there can be one.
func (l *leaderboard) post(ctx context.Context, transport messaging.Transport, one *watch, text string) error {
	if one.picture && l.pictures.browser != nil {
		screen := webPage{}.screen()
		screen.CutAfter = l.cutAfter

		picture, err := l.pictures.browser.Shoot(ctx, l.address, screen)
		if err == nil {
			return transport.SendImage(ctx, one.chat, messaging.Image{Data: picture.Data, MIME: pictureType, Caption: text})
		}

		l.log.WarnContext(ctx, "could not take a picture of the leaderboard", "error", err)
	}

	_, err := transport.SendText(ctx, one.chat, text)

	return err
}

// finish keeps what the group heard. It has it by now, so a stopping bot still writes
// it down.
func (l *leaderboard) finish(ctx context.Context, one *watch, stands *board.Standing, cheer string, now time.Time) error {
	here, mark := now.In(l.zone), stands.Mark()

	cheers := slices.Concat(one.cheers, []string{cheer})
	cheers = cheers[max(0, len(cheers)-keptCheers):]

	_, err := module.Change(context.WithoutCancel(ctx), l.database, `
UPDATE azumi_leaderboard SET position = ?, votes = ?, gap = ?, day = ?, told = ?, sent = ?, cheers = ?, problem = ''
WHERE chat = ?`,
		mark.Position, mark.Votes, mark.Gap, unasked.DayOf(here), one.toldOn(here)+1, now.Unix(), strings.Join(cheers, "\n"), one.chat)

	return err
}

func (l *leaderboard) keepProblem(ctx context.Context, chat messaging.Address, problem string) error {
	_, err := module.Change(context.WithoutCancel(ctx), l.database,
		`UPDATE azumi_leaderboard SET problem = ? WHERE chat = ?`, problem, chat)

	return err
}

func (l *leaderboard) query(ctx context.Context, which string, args ...any) ([]watch, error) {
	return module.Read(ctx, l.database, func(rows *sql.Rows) (watch, error) {
		var (
			one                watch
			ends, looked, sent int64
			cheers             string
		)

		err := rows.Scan(&one.chat, &one.isOn, &one.pattern, &one.QuietFrom, &one.QuietTo, &one.most, &one.onlyNews,
			&one.picture, &one.language, &one.note, &ends, &looked, &one.last.Position, &one.last.Votes, &one.last.Gap,
			&one.day, &one.told, &sent, &cheers, &one.problem)
		one.ends, one.looked, one.sent = time.Unix(ends, 0), time.Unix(looked, 0), time.Unix(sent, 0)

		if cheers != "" {
			one.cheers = strings.Split(cheers, "\n")
		}

		return one, err
	}, `
SELECT chat, is_on, pattern, quiet_from, quiet_to, most, only_news, picture, language, note, ends, looked,
    position, votes, gap, day, told, sent, cheers, problem
FROM azumi_leaderboard `+which, args...)
}

func deleteWatch(ctx context.Context, change *sql.Tx, chat messaging.Address) error {
	_, err := change.ExecContext(ctx, `DELETE FROM azumi_leaderboard WHERE chat = ?`, chat)
	if err != nil {
		return fmt.Errorf("delete who hears of the leaderboard: %w", err)
	}

	return nil
}
