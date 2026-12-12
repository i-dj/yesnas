package vm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArrive(t *testing.T) {
	v := VM{ID: "abcdefgh", Kind: "windows", Dir: t.TempDir()}
	s := &Service{list: []VM{v}, live: map[string]*now{}}
	dir := filepath.Join(v.drops(), "new-x")
	for _, p := range []string{filepath.Join(dir, "folder"), v.inbox()} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(dir, "a.txt"), filepath.Join(dir, clipName), filepath.Join(v.inbox(), "a.txt")} {
		_ = os.WriteFile(p, []byte("x"), 0o600)
	}
	for _, bad := range []string{"", v.Dir, v.drops(), v.inbox(), filepath.Join(dir, ".."), "/etc"} {
		if s.arrive(t.Context(), v.ID, bad) == nil {
			t.Error("should reject", bad)
		}
	}
	if err := s.arrive(t.Context(), v.ID, dir); err != nil {
		t.Fatal(err)
	}
	list, _ := os.ReadDir(v.inbox())
	if len(list) != 4 { // one with the same name was renamed, not overwritten
		t.Fatal(list)
	}
	if _, err := os.Stat(filepath.Join(v.inbox(), clipName)); err == nil {
		t.Fatal("a file must not be taken as the clipboard")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("not cleaned up")
	}
}
