package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The bot is built against this checkout, as its author would build it against a
// release, and its own test runs.
func TestTheNewBotBuildsAndPassesItsTest(t *testing.T) {
	t.Parallel()

	checkout, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}

	parent := t.TempDir()

	err = write(parent, project{Name: "greeter", Version: "v0.0.0"})
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(parent, "greeter")

	sums, err := os.ReadFile(filepath.Join(checkout, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}

	err = os.WriteFile(filepath.Join(dir, "go.sum"), sums, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	runGo(t, dir, "mod", "edit", "-replace=github.com/totallynotdavid/botkit="+checkout)
	runGo(t, dir, "test", "-mod=mod", "./...")
}

func TestNewLeavesAnExistingDirectoryAlone(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	mine := filepath.Join(parent, "greeter", "main.go")

	err := errors.Join(os.Mkdir(filepath.Dir(mine), 0o700), os.WriteFile(mine, []byte("mine"), 0o600))
	if err != nil {
		t.Fatal(err)
	}

	err = write(parent, project{Name: "greeter", Version: "master"})
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("write() = %v, want it to say the directory exists", err)
	}

	text, err := os.ReadFile(mine)
	if err != nil || string(text) != "mine" {
		t.Errorf("main.go is now %q, %v", text, err)
	}
}

func TestNewRefusesANameThatIsAPath(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"", "../greeter", "My Bot", "-v"} {
		err := write(t.TempDir(), project{Name: name, Version: "master"})
		if !errors.Is(err, errName) {
			t.Errorf("write(%q) = %v, want the name refused", name, err)
		}
	}
}

func runGo(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = dir
	// Without cgo, the bot needs no C compiler.
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %v: %v\n%s", args, err, out)
	}
}
