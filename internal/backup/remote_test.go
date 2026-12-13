package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"yesnas/internal/sharing"
)

func TestRemote(t *testing.T) {
	for _, kind := range []string{"smb", "nfs"} {
		a, b := t.TempDir(), t.TempDir()
		s := &Service{vols: &fakeVols{{Pool: "a", Path: a}}, Net: func() []sharing.Volume { return []sharing.Volume{{Pool: "n", Path: b, Kind: kind}} }}
		src := filepath.Join(a, "x")
		write(t, src+"/same", "same")
		write(t, src+"/locked", "locked")
		_ = os.Chmod(src+"/locked", 0o400)
		_ = os.Symlink("same", src+"/link")
		j := Job{ID: "1", Folder: "x-1", Srcs: []string{src}, Mode: "inc", Versions: 2}
		var r result
		for range 2 {
			var err error
			if r, err = s.copyTo(context.Background(), j, Dest{Vol: "n", Dir: "Backup"}, func(float64, int64) {}); err != nil {
				t.Fatal(kind, err)
			}
		}
		for _, f := range []string{"same", "locked"} {
			x, _ := os.Stat(filepath.Join(b, "Backup/x-1", folder(r.vers[0]), "x", f))
			y, _ := os.Stat(filepath.Join(b, "Backup/x-1", folder(r.vers[1]), "x", f))
			if !os.SameFile(x, y) {
				t.Error(kind, f, "copied again")
			}
		}
		if list, _ := filepath.Glob(filepath.Join(b, "Backup/x-1/.yesnas-test-*")); len(list) > 0 {
			t.Error("test files left", list)
		}
	}
	if (ability{}).fit("inc") == nil || (ability{}).fit("mirror") != nil {
		t.Error("fit")
	}
	dir := t.TempDir()
	_ = os.Chmod(dir, 0o500)
	if _, err := try(dir + "/x"); err == nil {
		t.Error("read-only folder accepted")
	}
}
