// Package program runs other programs, such as ffmpeg, with what they start.
package program

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	// waitDelay is how long the pipes may stay open once the program was killed.
	waitDelay = 2 * time.Second
	maxStderr = 4096
)

// Run runs cmd and returns what it wrote to stdout, and the end of what it wrote
// to stderr. When the context of cmd ends, the programs that it started end too.
func Run(cmd *exec.Cmd) (stdout []byte, stderr string, err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		killErr := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(killErr, syscall.ESRCH) {
			return os.ErrProcessDone
		}

		if killErr != nil {
			return fmt.Errorf("kill process group: %w", killErr)
		}

		return nil
	}
	cmd.WaitDelay = waitDelay

	var out bytes.Buffer

	tail := &tailWriter{limit: maxStderr}
	cmd.Stdout = &out
	cmd.Stderr = tail

	err = cmd.Run()
	if err != nil {
		err = fmt.Errorf("run %s: %w", cmd.Path, err)
	}

	return out.Bytes(), strings.TrimSpace(tail.String()), err
}

type tailWriter struct {
	limit int
	buf   []byte
}

func (t *tailWriter) Write(chunk []byte) (int, error) {
	t.buf = append(t.buf, chunk...)
	if extra := len(t.buf) - t.limit; extra > 0 {
		t.buf = bytes.Clone(t.buf[extra:])
	}

	return len(chunk), nil
}

func (t *tailWriter) String() string { return string(t.buf) }
