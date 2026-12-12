package snaps

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestPrevious(t *testing.T) {
	now := time.Date(2026, 12, 9, 2, 30, 0, 0, time.UTC) // Wednesday
	for _, c := range []struct{ every, want string }{{"hour", "12-09 02:00"}, {"day", "12-08 03:00"}, {"week", "12-07 03:00"}} {
		if got := previous(Policy{Every: c.every, At: "03:00"}, now).Format("01-02 15:04"); got != c.want {
			t.Error(c.every, got)
		}
	}
}

func TestExpired(t *testing.T) {
	now := time.Now()
	old := now.AddDate(0, 0, -8).UnixMilli()
	d := meta{Policy: Policy{Keep: 7}, Snaps: []Snap{{ID: "new", T: now.UnixMilli(), Auto: true}, {ID: "old", T: old, Auto: true}, {ID: "locked", T: old, Auto: true, Locked: true}, {ID: "manual", T: old}}}
	if got := expired(d, now); len(got) != 1 || got[0] != "old" {
		t.Error(got)
	}
}

func TestUsage(t *testing.T) {
	if all, n, err := usage("     Total   Exclusive  Set shared  Filename\n 100 42 58 /mnt/a b/x\n"); all != 100 || n != 42 || err != nil {
		t.Error(all, n, err)
	}
	k := int64(1)
	for want, list := range map[int][]Snap{
		0:  {{Size: -1}, {Size: -1}},
		1:  {{Size: -1, Total: &k}, {Size: -1, Total: &k}},
		-1: {{Size: -1, Total: &k}, {Size: 0, Total: &k}},
	} {
		if got := pending(list); got != want {
			t.Error(got, want)
		}
	}
}

func TestSafeDir(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "a/b"), 0o755)
	_ = os.Symlink("/etc", filepath.Join(root, "link"))
	for _, ok := range []string{"a", "a/b", "a/new"} {
		if err := safeDir(root, ok); err != nil {
			t.Error(ok, err)
		}
	}
	for _, bad := range []string{"", ".", "..", "/etc", "a/../..", "link", "link/x", ".snapshots"} {
		if safeDir(root, bad) == nil {
			t.Error("accepted", bad)
		}
	}
}

// Restore must delete the extras, change back what changed, and keep the excluded.
func TestMirror(t *testing.T) {
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip()
	}
	from, to := t.TempDir(), t.TempDir()
	write := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(from+"/Café 1", "old")
	write(to+"/Café 1", "newer")
	write(to+"/extra/x", "x")
	write(from+"/same", "v1")
	write(to+"/same", "v2")
	sec := time.Unix(1_700_000_000, 0)
	_ = os.Chtimes(from+"/same", sec, sec.Add(1000))
	_ = os.Chtimes(to+"/same", sec, sec.Add(2000))
	write(to+"/"+Folder+"/keep", "k")
	if err := mirror(t.Context(), from, to, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to + "/Café 1"); string(b) != "old" {
		t.Error(string(b))
	}
	if b, _ := os.ReadFile(to + "/same"); string(b) != "v1" {
		t.Error("same second, same size: not restored")
	}
	if _, err := os.Stat(to + "/extra"); err == nil {
		t.Error("extra kept")
	}
	if _, err := os.Stat(to + "/" + Folder + "/keep"); err != nil {
		t.Error("snapshots deleted")
	}
}

// Top level: only files are put back; added ones, folders and hidden ones are left alone.
func TestTop(t *testing.T) {
	if _, err := exec.LookPath("rsync"); err != nil {
		t.Skip()
	}
	from, to := t.TempDir(), t.TempDir()
	write := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for p, s := range map[string]string{"Café ü.png": "old", "-a\nb*": "odd", "#c": "c", "dir/x": "old", ".yesnas-upload-1": "old", Folder + "/m": "m"} {
		write(from+"/"+p, s)
	}
	for p, s := range map[string]string{"Café ü.png": "newer", "added": "new", "dir/x": "new", ".yesnas-upload-1": "new"} {
		write(to+"/"+p, s)
	}
	_ = os.Chmod(to, 0o711)
	if err := putBack(t.Context(), from, to, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"Café ü.png": "old", "-a\nb*": "odd", "#c": "c", "added": "new", "dir/x": "new", ".yesnas-upload-1": "new"} {
		if b, _ := os.ReadFile(to + "/" + p); string(b) != want {
			t.Errorf("%q: %q", p, b)
		}
	}
	if i, _ := os.Stat(to); i.Mode().Perm() != 0o711 {
		t.Error("pool folder mode changed", i.Mode())
	}
	if err := tidy(from); err != nil {
		t.Fatal(err)
	}
	if l, _ := filepath.Glob(from + "/.*"); len(l) != 0 {
		t.Error(l)
	}
}

func TestEscape(t *testing.T) {
	if escape(`a\b`) != `a\b` || escape(`a[1]\*`) != `a\[1]\\\*` {
		t.Error(escape(`a[1]\*`))
	}
}
