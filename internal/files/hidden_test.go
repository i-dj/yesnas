package files

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestListHidesSystemFolders(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"docker", "Personal", "Photos", ".cache", trashName, "lost+found", systemHome} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{shares: fakeShares{root}, SystemDirs: func() []string { return []string{filepath.Join(root, "docker")} }}
	s.personal.Dir = filepath.Join(root, "Personal")
	names := func(all bool) (shown, hid []string) {
		list, err := s.list(t.Context(), root, all)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range list {
			if e.Hidden {
				hid = append(hid, e.Name)
			} else {
				shown = append(shown, e.Name)
			}
		}
		slices.Sort(hid)
		return
	}
	if shown, hid := names(false); !slices.Equal(shown, []string{"Photos"}) || hid != nil {
		t.Errorf("default: %v %v", shown, hid)
	}
	if shown, hid := names(true); !slices.Equal(shown, []string{"Photos"}) || !slices.Equal(hid, []string{".cache", "Personal", "docker"}) {
		t.Errorf("all: %v %v", shown, hid)
	}
	if err := s.movable(filepath.Join(root, "docker")); err == nil {
		t.Error("docker folder can be moved")
	}
	if s.movable(filepath.Join(root, systemHome, "system")) == nil {
		t.Error("the saved system can be moved")
	}
	if err := s.movable(filepath.Join(root, "Photos")); err != nil {
		t.Error(err)
	}
}
