package pools

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestMkfs(t *testing.T) {
	const id = "0b7c1d3e-6a52-4c1b-9a3e-2f1d5c7b8a90"
	for level, skip := range map[string]bool{"Single drive": false, "RAID 0": true, "RAID 1": true, "RAID 5": true, "RAID 6": true} {
		for fs, flag := range map[string]string{"btrfs": "--nodiscard", "ext4": "nodiscard"} {
			file := filepath.Join(t.TempDir(), "disk")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			_ = os.Truncate(file, 512<<20)
			cmd := spec{name: "Pool", level: level, fs: fs}.mkfs(id, file)
			if slices.Contains(cmd, flag) != skip {
				t.Error(level, cmd)
			}
			if _, err := exec.LookPath(cmd[0]); err != nil {
				continue
			}
			if out, err := exec.Command(cmd[0], cmd[1:]...).CombinedOutput(); err != nil {
				t.Error(cmd, string(out))
			}
		}
	}
}
