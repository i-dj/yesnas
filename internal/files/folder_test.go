package files

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFolderWalk(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a.jpg", "trip/b.jpg", "trip/deep/c.mov", ".hidden/d.jpg", ".e.jpg", "people/bob/f.jpg", trashName + "/g.jpg"} {
		put(t, filepath.Join(dir, p), "x")
	}
	put(t, filepath.Join(out, "secret.jpg"), "secret")
	for from, to := range map[string]string{"link.jpg": filepath.Join(out, "secret.jpg"), "linked": out, "again.jpg": filepath.Join(dir, "a.jpg")} {
		if err := os.Symlink(to, filepath.Join(dir, from)); err != nil {
			t.Fatal(err)
		}
	}
	f := &Folder{Path: dir, root: root, skip: func(p string) bool { return p == filepath.Join(dir, "people/bob") }}
	defer f.Close()
	var got []string
	unread, err := f.Walk(context.Background(), func(name string, size int64) { got = append(got, name) })
	if err != nil || unread != 0 || !slices.Equal(got, []string{"a.jpg", "trip/b.jpg", "trip/deep/c.mov"}) {
		t.Fatal(got, unread, err)
	}
	file, st, err := f.Open("trip/b.jpg")
	if err != nil || st.Size() != 1 {
		t.Fatal(err)
	}
	file.Close()
	// a file swapped for a link after the walk
	for _, name := range []string{"link.jpg", "again.jpg", "linked/secret.jpg", "../x"} {
		if file, _, err := f.Open(name); err == nil {
			file.Close()
			t.Error("opened", name)
		}
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Walk(stopped, func(string, int64) {}); err == nil {
		t.Error("went on after being stopped")
	}
}
