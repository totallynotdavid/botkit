package web

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// minLine is how long a line is that says something, in bytes.
const minLine = 40

// wordsOf returns the words of text without accents, in lower case, each once. A
// single letter is no word, but a digit is.
func wordsOf(text string) []string {
	var words []string

	for _, word := range split(text) {
		if (len(word) > 1 || unicode.IsDigit(rune(word[0]))) && !slices.Contains(words, word) {
			words = append(words, word)
		}
	}

	return words
}

func split(text string) []string {
	plain := strings.Map(func(char rune) rune {
		if unicode.Is(unicode.Mn, char) {
			return -1
		}

		return unicode.ToLower(char)
	}, norm.NFD.String(text))

	return strings.FieldsFunc(plain, func(char rune) bool { return !unicode.IsLetter(char) && !unicode.IsDigit(char) })
}

// hits counts the words that text has, also as the start of a longer word, so
// that a singular finds its plural.
func hits(text string, words []string) int {
	has := split(text)
	count := 0

	for _, word := range words {
		if slices.ContainsFunc(has, func(other string) bool { return strings.HasPrefix(other, word) }) {
			count++
		}
	}

	return count
}

func shareOf(text string, words []string) float64 {
	return float64(hits(text, words)) / float64(len(words))
}

// passages returns the lines of text with the most of the words, in their order,
// up to limit characters. The answer is often far from the start of a page.
func passages(text string, words []string, limit int) string {
	if len([]rune(text)) <= limit {
		return text
	}

	type line struct {
		position, hits int
		text           string
	}

	contents := strings.Split(text, "\n")
	lines := make([]line, 0, len(contents))

	for position, content := range contents {
		next := line{position: position, hits: hits(content, words), text: content}
		// A short line without a word or a number is most often a menu.
		if next.hits > 0 || len(content) >= minLine || strings.ContainsAny(content, "0123456789") {
			lines = append(lines, next)
		}
	}

	slices.SortStableFunc(lines, func(a, b line) int { return cmp.Compare(b.hits, a.hits) })

	var kept []line

	for _, next := range lines {
		next.text = shorten(next.text, limit)
		limit -= len([]rune(next.text))
		kept = append(kept, next)

		if limit <= 0 {
			break
		}
	}

	slices.SortFunc(kept, func(a, b line) int { return cmp.Compare(a.position, b.position) })

	chosen := make([]string, len(kept))
	for position, one := range kept {
		chosen[position] = one.text
	}

	return strings.Join(chosen, "\n")
}
