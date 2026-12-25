package jukebox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/risinghq/botkit/messaging"
)

// library is the folder of music the operator gives the bot, or "" for none.
type library string

// titles maps the title of each file, its name without the extension, to its
// name, and lists the titles in order. Folders and hidden files are left out.
func (l library) titles() (files map[string]string, titles []string, err error) {
	if l == "" {
		return nil, nil, nil
	}

	entries, err := os.ReadDir(string(l))
	if err != nil {
		return nil, nil, fmt.Errorf("list the music: %w", err)
	}

	files = map[string]string{}

	for _, entry := range entries {
		file := entry.Name()
		if !entry.Type().IsRegular() || strings.HasPrefix(file, ".") {
			continue
		}

		title := strings.TrimSuffix(file, filepath.Ext(file))
		files[title] = file
		titles = append(titles, title)
	}

	return files, titles, nil
}

// read returns the track that asked names: the one with that title, or the only
// one whose title holds it.
func (l library) read(asked string) (title string, data []byte, err error) {
	files, titles, err := l.titles()
	if err != nil {
		return "", nil, err
	}

	var found []string

	for _, candidate := range titles {
		if strings.EqualFold(candidate, asked) {
			found = []string{candidate}

			break
		}

		if strings.Contains(strings.ToLower(candidate), strings.ToLower(asked)) {
			found = append(found, candidate)
		}
	}

	switch len(found) {
	case 0:
		return "", nil, messaging.Refuse("I have no track called %s.", asked)
	case 1:
	default:
		return "", nil, messaging.Refuse("Which one: %s?", strings.Join(found, ", "))
	}

	data, err = fs.ReadFile(os.DirFS(string(l)), files[found[0]])
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, messaging.Refuse("**%s** is gone.", found[0])
	}

	if err != nil {
		return "", nil, fmt.Errorf("read a track: %w", err)
	}

	return found[0], data, nil
}
