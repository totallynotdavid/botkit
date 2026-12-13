// Command new writes a bot to start from: its program, a test, and a readme.
//
//	go run github.com/totallynotdavid/botkit/cmd/new@latest greeter
package main

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"text/template"
)

const (
	dirMode   = 0o755
	fileMode  = 0o644
	usageExit = 2
)

var errName = errors.New("a bot's name has lowercase letters, digits, and hyphens, and starts with a letter")

//go:embed templates
var templates embed.FS

// project is what the templates use.
type project struct {
	Name string
	// Version is the botkit version the bot requires.
	Version string
}

func main() {
	if len(os.Args) != usageExit {
		fmt.Fprintln(os.Stderr, "usage: new <name>")
		os.Exit(usageExit)
	}

	name := os.Args[1]

	err := write(".", project{Name: name, Version: version()})
	if err != nil {
		fmt.Fprintln(os.Stderr, "new:", err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "Wrote %s. Try it:\n\n  cd %s\n  go mod tidy\n  go run . --repl\n", name, name)
}

// write makes the directory of the project in parent. It fails if there is one
// already, so it never touches a file somebody wrote.
func write(parent string, bot project) error {
	if !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(bot.Name) {
		return fmt.Errorf("%q: %w", bot.Name, errName)
	}

	// Go code is full of the default delimiters.
	parsed, err := template.New("").Delims("<<", ">>").ParseFS(templates, "templates/*")
	if err != nil {
		return fmt.Errorf("read the templates: %w", err)
	}

	dir := filepath.Join(parent, bot.Name)

	err = os.Mkdir(dir, dirMode) //nolint:gosec // source code, with no secret in it.
	if err != nil {
		return fmt.Errorf("make the bot's directory: %w", err)
	}

	for _, file := range parsed.Templates() {
		err = writeFile(dir, file, bot)
		if err != nil {
			return err
		}
	}

	return nil
}

func writeFile(dir string, file *template.Template, bot project) error {
	name := strings.TrimSuffix(file.Name(), ".tmpl")
	if name == "gitignore" {
		name = ".gitignore"
	}

	var text strings.Builder

	err := file.Execute(&text, bot)
	if err != nil {
		return fmt.Errorf("fill in %s: %w", name, err)
	}

	err = os.WriteFile(filepath.Join(dir, name), []byte(text.String()), fileMode) //nolint:gosec // source code, with no secret in it.
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}

	return nil
}

// version is the botkit version that this command is part of. Run from a
// checkout it has none, and go mod tidy turns the branch into one.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || !strings.HasPrefix(info.Main.Version, "v") || strings.Contains(info.Main.Version, "+") {
		return "master"
	}

	return info.Main.Version
}
