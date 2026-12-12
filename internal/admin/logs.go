package admin

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"syscall"

	"yesnas/internal/sys"
)

const (
	journalDir = "/var/log/journal"
	// journalKeep is the system log kept after cleanup, enough to investigate recent problems
	journalKeep = "500M"
)

// cleanLogs trims the system log to journalKeep: it rotates the file being written first, otherwise it cannot be cleared.
func cleanLogs(ctx context.Context) (string, error) {
	before := journalSize()
	_ = sys.Run(ctx, "journalctl", "--rotate")
	if err := sys.Run(ctx, "journalctl", "--vacuum-size="+journalKeep); err != nil {
		return "", err
	}
	freed := max(before-journalSize(), 0)
	return fmt.Sprintf("Cleaned up system logs and freed %.1f GB", float64(freed)/1e9), nil
}

func journalSize() (n int64) {
	_ = filepath.WalkDir(journalDir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Sys().(*syscall.Stat_t).Blocks * 512
			}
		}
		return nil
	})
	return n
}
