package sharing

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"yesnas/internal/storage"
)

type noLayout struct{}

func (noLayout) Layout() *storage.Layout { return nil }

func TestDirsHidden(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"photos", "docker", "Personal", ".cache", ".yesnas", ".yesnas-trash", "lost+found"} {
		_ = os.Mkdir(filepath.Join(root, d), 0o755)
	}
	s := &Service{
		disks:    noLayout{},
		Net:      func() []Volume { return []Volume{{Pool: "p", Path: root, Name: "Pool"}} },
		Personal: func() string { return filepath.Join(root, "Personal") },
		System:   func() []string { return []string{filepath.Join(root, "docker") + "/"} },
	}
	got, err := s.dirs(root, "", false)
	if err != nil || !slices.Equal(got.Dirs, []string{"photos"}) || len(got.Hidden) != 0 {
		t.Fatal("default", got, err)
	}
	got, _ = s.dirs(root, "", true)
	if !slices.Equal(got.Dirs, []string{".cache", "Personal", "docker", "photos"}) || !slices.Equal(got.Hidden, []string{".cache", "Personal", "docker"}) {
		t.Fatal("all", got)
	}
}
