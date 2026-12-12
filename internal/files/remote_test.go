package files

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

func TestClouds(t *testing.T) {
	got := parseClouds("46 48 0:37 / /sys/fs/fuse/connections rw shared:20 - fusectl fusectl rw\n1176 48 0:117 / /mnt/onedrive rw,nosuid shared:747 - fuse.rclone r: rw\n")
	if len(got) != 1 || !got[unix.Mkdev(0, 117)] {
		t.Fatal(got)
	}
}

func TestEach(t *testing.T) {
	got := each([]int{1, 2, 3, 4}, func(n int) (int, error) {
		if n == 3 {
			return 0, errors.New("x")
		}
		return n * 2, nil
	})
	if !slices.Equal(got, []int{2, 4, 8}) {
		t.Fatal(got)
	}
}

func TestRemoveCloud(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a")
	_ = os.MkdirAll(dir+"/b/c", 0o700)
	for _, f := range []string{"/1", "/b/2", "/b/c/3"} {
		_ = os.WriteFile(dir+f, nil, 0o600)
	}
	if err := removeCloud(dir); err != nil || exists(dir) {
		t.Fatal(err)
	}
	if err := removeCloud(dir); err != nil {
		t.Fatal(err)
	}
}
