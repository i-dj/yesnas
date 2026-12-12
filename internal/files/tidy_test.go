package files

import (
	"os"
	"path/filepath"
	"testing"
)

// After migration, only the empty user-named folders in the old location are deleted; other folders and those with files are left alone, and the old location stays if it is not empty
func TestTidy(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "Documents")
	for _, d := range []string{"www", "admin", "My empty folder"} {
		os.MkdirAll(filepath.Join(old, d), 0o755)
	}
	os.WriteFile(filepath.Join(old, "admin", "a.txt"), []byte("a"), 0o644)
	s := &Service{shares: fakeShares{root}, Users: func() []string { return []string{"www", "admin", "pwd"} }}
	if s.tidy(old) {
		t.Error("old still has files, should not be done")
	}
	for d, keep := range map[string]bool{"www": false, "admin": true, "My empty folder": true} {
		if _, err := os.Stat(filepath.Join(old, d)); (err == nil) != keep {
			t.Errorf("%s: keep=%v err=%v", d, keep, err)
		}
	}
	// the old location is deleted only when all are empty; a whole drive is not deleted
	os.RemoveAll(filepath.Join(old, "admin"))
	os.Remove(filepath.Join(old, "My empty folder"))
	if !s.tidy(old) || exists(old) {
		t.Error("empty old location should be removed")
	}
	os.MkdirAll(filepath.Join(root, "www"), 0o755)
	if !s.tidy(root) || !exists(root) || exists(filepath.Join(root, "www")) {
		t.Error("place itself must stay")
	}
}
