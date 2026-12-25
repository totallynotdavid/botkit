package azumi

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/risinghq/botkit/ai"
	"github.com/risinghq/botkit/internal/board"
)

const (
	inSpanish = "Spanish"
	inEnglish = "English"

	clockTime = "15:04"

	// maxCheer and fewestVoice are in characters. A shorter answer of the bot says
	// little about how it talks.
	maxCheer    = 140
	fewestVoice = 12
	maxVoice    = 8

	cheerRules = `You write the last line of a message to a group chat. The message says how the project of the group stands in a public vote, and your line gets people to vote for it.

- Write one line, and only that line: no greeting, no explanation, no quotation marks.
- Never write a number, neither in digits nor in words: no votes, no positions, no places. The message has them already.
- Write no link. One comes after your line.
- Name no other project.
- Say nothing about what the project is or does. You do not know it.
- Sound like the examples of how you talk in this group: the same tone, length, slang and use of emoji. You are a member, not an advertisement.
- You can put a word in **bold**, and use no other Markdown.`
)

// wording is an announcement in one language. The formats take what their names say,
// in the order of the arguments in the lines below.
type wording struct {
	vote, votes, moreVote, moreVotes string

	// head takes the name, the position, tied or nothing, how many projects there are,
	// the votes, and a note on an old count.
	head, tied, oldCount, oldCountOf string
	// These take the votes to go, the names of a place, and its votes.
	overtake, takeFirst, toFirst string
	first, sharedFirst           string
	// These take votes, and the names of the place behind.
	ahead, behind string

	andMore, voteHere string
	cheers            map[board.Situation][]string
}

func wordingIn(language string) *wording {
	if language == inEnglish {
		return &wording{
			vote: "%d vote", votes: "%d votes", moreVote: "%d more vote", moreVotes: "%d more votes",
			head: "**%s** · #%d%s of %d · %s%s", tied: " (tied)",
			oldCount: " (an old count)", oldCountOf: " (counted at %s)",
			overtake: "**%s** and we pass %s (%d).", takeFirst: "**%s** and **first place** is ours (%s, %d).",
			toFirst: "**%s** for **first place** (%s, %d).",
			first:   "We are in **first place**", sharedFirst: "We share **first place**",
			ahead: ", %s ahead of %s", behind: "%s behind us: %s.",
			andMore: "%s and %d more", voteHere: "Vote here 👇",
			cheers: map[board.Situation][]string{
				board.FarBehind:     {"Voting takes less time than reading this.", "Did you vote yet? Now is a good time.", "Every single vote moves us."},
				board.WithinReach:   {"We can catch them if we all vote.", "A small push from this group does it.", "So close. Bring a friend."},
				board.PhotoFinish:   {"It gets decided right now.", "Your vote could be the one that does it.", "We can almost touch them."},
				board.LeadingChased: {"They are right behind us, do not let go.", "Up here, but not for free.", "Keep voting, they are coming."},
				board.LeadingSafe:   {"On top, and we stay there.", "This is what a team looks like.", "Let us keep it that way."},
			},
		}
	}

	return &wording{
		vote: "%d voto", votes: "%d votos", moreVote: "%d voto más", moreVotes: "%d votos más",
		head: "**%s** · #%d%s de %d · %s%s", tied: " (empate)",
		oldCount: " (conteo no actualizado)", oldCountOf: " (conteo de las %s)",
		overtake: "Con **%s** pasamos a %s (%d).", takeFirst: "Con **%s** tomamos el **primer puesto** (%s, %d).",
		toFirst: "Con **%s** llegamos al **primer puesto** (%s, %d).",
		first:   "Estamos en el **primer puesto**", sharedFirst: "Compartimos el **primer puesto**",
		ahead: ", con %s de ventaja sobre %s", behind: "A %s, detrás de nosotros: %s.",
		andMore: "%s y %d más", voteHere: "Se vota aquí 👇",
		cheers: map[board.Situation][]string{
			board.FarBehind:     {"Votar toma menos que leer esto.", "¿Ya votaste? Todavía hay tiempo.", "Cada voto nos mueve."},
			board.WithinReach:   {"Si votamos todos, los alcanzamos.", "Con un empujón del grupo se logra.", "Falta poquito. Pásale la voz a alguien."},
			board.PhotoFinish:   {"Se define ahorita.", "Tu voto puede ser el que lo logre.", "Ya casi los tocamos."},
			board.LeadingChased: {"Vienen pegados, no aflojemos.", "Arriba, pero no de gratis.", "Sigan votando, que nos alcanzan."},
			board.LeadingSafe:   {"Arriba, y aquí nos quedamos.", "Así se ve un equipo.", "A mantenerlo."},
		},
	}
}

func (w *wording) count(votes int) string { return plural(votes, w.vote, w.votes) }

// toPass is how many votes overtake place.
func (w *wording) toPass(place *board.Place) string {
	return plural(place.Gap+1, w.moreVote, w.moreVotes)
}

func plural(count int, one, many string) string {
	if count == 1 {
		return fmt.Sprintf(one, count)
	}

	return fmt.Sprintf(many, count)
}

func (w *wording) names(place *board.Place) string {
	if len(place.Names) == 1 {
		return place.Names[0]
	}

	return fmt.Sprintf(w.andMore, place.Names[0], len(place.Names)-1)
}

// announce is the message without its last lines. The times are those of zone.
func (w *wording) announce(stands *board.Standing, zone *time.Location) string {
	tied := ""
	if stands.IsTied {
		tied = w.tied
	}

	head := fmt.Sprintf(w.head, stands.Name, stands.Position, tied, stands.Of, w.count(stands.Votes), w.age(stands, zone))

	return head + "\n\n" + strings.Join(w.race(stands), "\n")
}

func (w *wording) age(stands *board.Standing, zone *time.Location) string {
	switch {
	case stands.IsCurrent:
		return ""
	case stands.CountedAt.IsZero():
		return w.oldCount
	default:
		return fmt.Sprintf(w.oldCountOf, stands.CountedAt.In(zone).Format(clockTime))
	}
}

// race is what separates the project from those around it.
func (w *wording) race(stands *board.Standing) []string {
	next, first, chaser := stands.Next, stands.First, stands.Chaser

	if next == nil {
		line := w.first
		if stands.IsTied {
			line = w.sharedFirst
		}

		if chaser != nil {
			line += fmt.Sprintf(w.ahead, w.count(chaser.Gap), w.names(chaser))
		}

		return []string{line + "."}
	}

	var lines []string

	if stands.IsNextFirst() {
		lines = append(lines, fmt.Sprintf(w.takeFirst, w.toPass(next), w.names(next), next.Votes))
	} else {
		lines = append(lines,
			fmt.Sprintf(w.overtake, w.toPass(next), w.names(next), next.Votes),
			fmt.Sprintf(w.toFirst, w.toPass(first), w.names(first), first.Votes))
	}

	if chaser != nil {
		lines = append(lines, fmt.Sprintf(w.behind, w.count(chaser.Gap), w.names(chaser)))
	}

	return lines
}

// cheer is the line for situation that was not said for the longest time.
func (w *wording) cheer(situation board.Situation, said []string) string {
	lastSaid := func(line string) int {
		for index, one := range slices.Backward(said) {
			if one == line {
				return index
			}
		}

		return -1
	}

	return slices.MinFunc(w.cheers[situation], func(one, other string) int { return lastSaid(one) - lastSaid(other) })
}

// cheerOrder asks the model for the last line. It gets no numbers, so that it cannot
// get one wrong. said are the lines of the last times.
func cheerOrder(situation board.Situation, language, note string, voice, said []string) ai.Order {
	shape := map[board.Situation]string{
		board.FarBehind:     "The project is well behind the next place. One push will not close that.",
		board.WithinReach:   "The project is a little behind the next place. The group could close that today.",
		board.PhotoFinish:   "The project is almost level with the next place.",
		board.LeadingChased: "The project is in the lead, and the next one is right behind it.",
		board.LeadingSafe:   "The project is in the lead by a good distance.",
	}[situation]

	parts := []string{shape}

	if len(voice) > 0 {
		parts = append(parts, "This is how you talk in this group. Write in its language:\n"+bulleted(voice))
	} else {
		parts = append(parts, "You have not talked in this group yet. Be short, plain and warm, and write in "+language+".")
	}

	if note != "" {
		parts = append(parts, "How the group wants you to sound, which counts more than the examples: "+note)
	}

	if len(said) > 0 {
		parts = append(parts, "You sent these lines before. Write one that starts and thinks differently:\n"+bulleted(said))
	}

	return ai.Order{Rules: cheerRules, Text: strings.Join(parts, "\n\n"), MaxTokens: cheerTokens}
}

func bulleted(lines []string) string { return "- " + strings.Join(lines, "\n- ") }

// voiceOf picks from the last answers of the bot those that show how it talks, the
// newest first.
func voiceOf(past []ai.Exchange) []string {
	var voice []string

	for index := range slices.Backward(past) {
		line := strings.Join(strings.Fields(past[index].Answer), " ")
		if utf8.RuneCountInString(line) > fewestVoice && !strings.HasPrefix(line, "http") && len(voice) < maxVoice {
			voice = append(voice, line)
		}
	}

	return voice
}

// usableCheer is what the model wrote, or "" when it broke a rule that can be checked.
func usableCheer(wrote string) string {
	line := strings.TrimSpace(strings.Trim(strings.TrimSpace(wrote), `"'“”‘’«»`))
	hasLink := strings.Contains(line, "://") || strings.Contains(line, "www.")

	if hasLink || strings.ContainsFunc(line, unicode.IsNumber) || strings.Contains(line, "\n") ||
		utf8.RuneCountInString(line) > maxCheer {
		return ""
	}

	return line
}
