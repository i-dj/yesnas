// Package sys has small system tools used everywhere: running commands, local time, command progress output.
package sys

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Run runs a command; on failure it logs the output and returns the last line as the reason.
func Run(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err == nil {
		return nil
	}
	slog.Error("run", "cmd", name, "args", args, "err", err, "out", string(out))
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return fmt.Errorf("%s failed: %s", name, cmp.Or(lines[len(lines)-1], err.Error()))
}

// Now is the current time in the system time zone. The time zone is read every time, so changing it needs no restart.
func Now() time.Time {
	if b, err := os.ReadFile("/etc/localtime"); err == nil {
		if loc, err := time.LoadLocationFromTZData("Local", b); err == nil {
			return time.Now().In(loc)
		}
	}
	return time.Now()
}

// SplitProgress is for bufio.Scanner: \r also counts as a newline, so rsync and similar can refresh progress.
func SplitProgress(b []byte, eof bool) (int, []byte, error) {
	if i := bytes.IndexAny(b, "\r\n"); i >= 0 {
		return i + 1, b[:i], nil
	}
	if eof && len(b) > 0 {
		return len(b), b, nil
	}
	return 0, nil, nil
}
