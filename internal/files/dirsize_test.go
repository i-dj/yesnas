package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDirSize(t *testing.T) {
	root := t.TempDir()
	for p, n := range map[string]int{"a.txt": 3, "sub/b.bin": 10, trashName + "/old": 100, ".snapshots/s": 1000} {
		p = filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, make([]byte, n), 0o644)
	}
	os.Symlink("/usr", filepath.Join(root, "link")) // do not follow links
	size, files, err := dirSize(context.Background(), root, nil)
	if err != nil || size != 13 || files != 2 {
		t.Errorf("size=%d files=%d err=%v", size, files, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := dirSize(ctx, root, nil); err == nil {
		t.Error("cancelled walk should stop")
	}
}
