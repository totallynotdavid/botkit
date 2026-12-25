package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	liveChat = "live_chat"
	// original marks the subtitles that YouTube heard. It also offers their
	// translations into some hundred languages.
	original = "-orig"
)

// Line is what is said at one moment of a video.
type Line struct {
	At   time.Duration
	Text string
}

// Speech is what is said in a video.
type Speech struct {
	Language string
	// Heard is whether YouTube wrote it down by itself, with mistakes.
	Heard bool
	Lines []Line
}

func (s Speech) String() string {
	texts := make([]string, 0, len(s.Lines))
	for _, line := range s.Lines {
		texts = append(texts, line.Text)
	}

	return strings.Join(texts, " ")
}

// Languages are those of the subtitles, without the translations of YouTube.
func (v *Video) Languages() []string {
	var languages []string

	for _, name := range v.captions() {
		language := strings.TrimSuffix(name, original)
		if !slices.Contains(languages, language) {
			languages = append(languages, language)
		}
	}

	return languages
}

// captions are the names of the subtitles, from the best to the worst: those that
// a person wrote in the spoken language, those that YouTube heard, and then what a
// person wrote in English and in other languages.
func (v *Video) captions() []string {
	written := slices.Sorted(maps.Keys(v.Written))
	written = slices.DeleteFunc(written, func(name string) bool { return name == liveChat })
	heard := slices.Sorted(maps.Keys(v.Automatic))

	isSpoken := func(name string) bool { return v.Language != "" && isOf(name, v.Language) }
	isOriginal := func(name string) bool { return strings.HasSuffix(name, original) }
	isEnglish := func(name string) bool { return isOf(name, "en") }
	isAny := func(string) bool { return true }

	var best []string

	for _, group := range []struct {
		names []string
		fits  func(string) bool
	}{
		{written, isSpoken}, {heard, isOriginal}, {heard, isSpoken}, {written, isEnglish}, {written, isAny},
	} {
		for _, name := range group.names {
			if group.fits(name) && !slices.Contains(best, name) {
				best = append(best, name)
			}
		}
	}

	return best
}

// captionsIn is the name of the best subtitles in language, or in any when it is
// empty. It is empty when there are none.
func (v *Video) captionsIn(language string) string {
	for _, name := range v.captions() {
		if language == "" || isOf(name, language) {
			return name
		}
	}

	return ""
}

// isOf is whether the subtitles are in language or a kind of it: es-419 is of es,
// and est is not.
func isOf(name, language string) bool {
	return name == language || strings.HasPrefix(name, language+"-")
}

// Listen reads what is said in a video, in the spoken language when language is
// empty. It fails with ErrNoCaptions when there are no such subtitles.
func (c *Client) Listen(ctx context.Context, video *Video, language string) (said Speech, err error) {
	name := video.captionsIn(language)
	if name == "" {
		return Speech{}, ErrNoCaptions
	}

	dir, err := video.unpack()
	if err != nil {
		return Speech{}, err
	}

	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()

	_, err = c.run(ctx, lookTimeout, dir, "--load-info-json", infoFile, "--skip-download",
		"--write-subs", "--write-auto-subs", "--sub-langs", name, "--sub-format", "json3", "--output", "subtitles")
	if err != nil {
		return Speech{}, err
	}

	// #nosec G304 -- it is a file of the folder that was just made.
	raw, err := os.ReadFile(filepath.Join(dir, filepath.Base("subtitles."+name+".json3")))
	if err != nil {
		return Speech{}, fmt.Errorf("read the subtitles: %w", err)
	}

	lines, err := parseLines(raw)
	if err != nil {
		return Speech{}, err
	}

	if len(lines) == 0 {
		return Speech{}, ErrNoCaptions
	}

	_, isWritten := video.Written[name]

	return Speech{Language: strings.TrimSuffix(name, original), Heard: !isWritten, Lines: lines}, nil
}

func parseLines(raw []byte) ([]Line, error) {
	var subtitles struct {
		Events []struct {
			Start    int64 `json:"tStartMs"`
			Segments []struct {
				Text string `json:"utf8"`
			} `json:"segs"`
		} `json:"events"`
	}

	err := json.Unmarshal(raw, &subtitles)
	if err != nil {
		return nil, fmt.Errorf("read the subtitles: %w", err)
	}

	lines := make([]Line, 0, len(subtitles.Events))

	for _, event := range subtitles.Events {
		var spoken strings.Builder

		for _, segment := range event.Segments {
			spoken.WriteString(segment.Text)
		}

		text := strings.Join(strings.Fields(spoken.String()), " ")
		if text != "" {
			lines = append(lines, Line{At: time.Duration(event.Start) * time.Millisecond, Text: text})
		}
	}

	return lines, nil
}
