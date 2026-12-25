package spam

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/risinghq/botkit/messaging"
)

const (
	floodWindow   = 10 * time.Second
	floodMessages = 5
	repeatWindow  = time.Minute
	repeats       = 3
	// newcomerMessages is how many messages a new member writes before they may
	// share a link.
	newcomerMessages = 3
)

var link = regexp.MustCompile(`(?i)(https?://|\bwww\.|\bt\.me/|\bwa\.me/|\bdiscord\.gg/)`)

type member struct {
	chat, user messaging.Address
}

type said struct {
	text string
	at   time.Time
}

// rate remembers what each member wrote lately in each chat. Only Screen reads
// it, one message at a time, so it needs no lock.
type rate struct {
	recent map[member][]said
}

func newRate() *rate { return &rate{recent: make(map[member][]said)} }

// add records msg and returns what its author did too often, or "".
func (r *rate) add(msg messaging.Message) string {
	key := member{chat: msg.Chat, user: msg.User}
	text := normalize(msg.Text)

	recent := slices.DeleteFunc(r.recent[key], func(old said) bool { return msg.Time.Sub(old.at) >= repeatWindow })
	recent = append(recent, said{text: text, at: msg.Time})
	r.recent[key] = recent

	var fast, same int

	for _, old := range recent {
		if msg.Time.Sub(old.at) < floodWindow {
			fast++
		}

		if text != "" && old.text == text {
			same++
		}
	}

	switch {
	case fast > floodMessages:
		return "flooding"
	case same >= repeats:
		return "repeating a message"
	default:
		return ""
	}
}

// judge returns why msg is spam, or "" when it is not.
func (f *filter) judge(ctx context.Context, msg messaging.Message) (string, error) {
	// An edit is the same message again, so it does not count.
	if !msg.Edited {
		often := f.rate.add(msg)
		if often != "" {
			return often, nil
		}
	}

	words, err := f.store.words(ctx, msg.Community)
	if err != nil {
		return "", err
	}

	if slices.ContainsFunc(words, holds(msg.Text)) {
		return "a blocked word", nil
	}

	known, err := f.store.isSample(ctx, msg.Community, normalize(msg.Text))
	if err != nil || known {
		return "known spam", err
	}

	if !link.MatchString(msg.Text) {
		return "", nil
	}

	newcomer, err := f.store.isNewcomer(ctx, msg.Community, msg.User)
	if err != nil || !newcomer {
		return "", err
	}

	return "a link from a newcomer", nil
}

// holds reports whether text has the words of a blocked entry, as whole words.
func holds(text string) func(blocked string) bool {
	padded := " " + plain(text) + " "

	return func(blocked string) bool { return strings.Contains(padded, " "+blocked+" ") }
}

// plain keeps the words of text, lowercased and apart by one space.
func plain(text string) string {
	separates := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }

	return strings.Join(strings.FieldsFunc(strings.ToLower(text), separates), " ")
}
