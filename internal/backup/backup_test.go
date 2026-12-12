package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"yesnas/internal/sharing"
)

type fakeVols []sharing.Volume

func (f *fakeVols) Volumes() []sharing.Volume { return *f }

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "-"
	}
	return string(b)
}

func TestCopy(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	vols := &fakeVols{{Pool: "a", Path: a}, {Pool: "b", Path: b}}
	s := &Service{vols: vols}
	src, root := filepath.Join(a, "Photos"), filepath.Join(b, "Backup", "x-1")
	write(t, src+"/same", "same")
	write(t, src+"/edit", "one")
	j := Job{ID: "1", Folder: "x-1", Srcs: []string{src}, Mode: "inc", Versions: 2}
	d := Dest{Vol: "b", Dir: "Backup"}
	run := func() []int64 {
		t.Helper()
		r, err := s.copyTo(context.Background(), j, d, func(float64) {})
		if err != nil {
			t.Fatal(err)
		}
		t.Log(r.note, r.size)
		if n := uint64(len(read(src+"/same")) + len(read(src+"/edit"))); read(src+"/same") != "-" && r.size != n {
			t.Error("size", r.size, n)
		}
		return r.vers
	}
	run()
	write(t, src+"/edit", "three")
	v := run()
	if len(v) != 2 {
		t.Fatal(v)
	}
	at := func(i int, f string) string { return filepath.Join(root, folder(v[i]), "Photos", f) }
	if read(at(0, "edit")) != "three" || read(at(1, "edit")) != "one" {
		t.Error("old version changed")
	}
	x, _ := os.Stat(at(0, "same"))
	y, _ := os.Stat(at(1, "same"))
	if !os.SameFile(x, y) {
		t.Error("unchanged file copied again")
	}
	os.Remove(src + "/same")
	if v = run(); len(v) != 2 || read(at(0, "same")) != "-" || read(at(1, "same")) != "same" {
		t.Error("third version", v)
	}
	// when storage isn't mounted, existing backups must not be touched
	*vols = fakeVols{{Pool: "b", Path: b}}
	j.Mode = "mirror"
	if _, err := s.copyTo(context.Background(), j, d, func(float64) {}); err == nil || read(at(0, "edit")) != "three" {
		t.Error("ran without source", err)
	}
	*vols = fakeVols{{Pool: "a", Path: a}, {Pool: "b", Path: b}}
	if v = run(); len(v) != 1 || read(at(0, "edit")) != "three" {
		t.Error("mirror", v)
	}
}

func TestRuns(t *testing.T) {
	s := &Service{list: []*Job{{ID: "1"}}}
	for i := range int64(keepRuns + 5) {
		s.record("1", Run{Time: i})
	}
	if r := s.list[0].Runs; len(r) != keepRuns || r[0].Time != keepRuns+4 {
		t.Error(len(r), r[0])
	}
	if summary("Incremental", 0) != "No new content" || summary("Full", 0) != "Full 0 B" {
		t.Error("summary")
	}
}

func TestPrevious(t *testing.T) {
	now := time.Date(2026, 12, 7, 2, 30, 0, 0, time.UTC) // Monday
	for p, want := range map[string]string{"Hourly": "12-07 02:00", "Daily at 02:00": "12-07 02:00", "Daily at 03:00": "12-06 03:00", "Sundays at 03:00": "12-06 03:00", "Mondays at 03:00": "11-30 03:00"} {
		if got := previous(p, now).Format("01-02 15:04"); got != want {
			t.Errorf("%s: %s", p, got)
		}
	}
	for p, want := range map[string]string{"Hourly": "12-07 03:00", "Daily at 02:00": "12-08 02:00", "Daily at 03:00": "12-07 03:00", "Sundays at 03:00": "12-13 03:00", "Mondays at 03:00": "12-07 03:00"} {
		if got := next(p, now).Format("01-02 15:04"); got != want {
			t.Errorf("next %s: %s", p, got)
		}
	}
	if validPlan("Octodays at 03:00") {
		t.Error("bad weekday accepted")
	}
	if !previous(manual, now).IsZero() || !next(manual, now).IsZero() {
		t.Error("manual")
	}
}

func TestSpot(t *testing.T) {
	s := &Service{list: []*Job{
		{ID: "a", Dests: []Dest{{Vol: "v", Dir: "used"}}},
		{ID: "b", Folder: "Photos-b", Dests: []Dest{{Vol: "v", Dir: "earlier"}}},
	}}
	for _, x := range []struct {
		name, dir string
		names     []string
		want      string
	}{
		{"Photos", "new", nil, ""},
		{"Photos", "new", []string{"My files", "Photos"}, ""},
		{"Photos", "earlier", []string{"Photos-b"}, ""},
		{"Photos", "used", nil, "Photos"}, // another job hasn't started yet, so it is empty
		{"Photos", "new", []string{"Latest", "Photos", "Photos 2"}, "Photos 3"},
		{"old", "used", nil, "Back up old"},
		{"...", "used", nil, "Back up"},
	} {
		if got := s.spot(Job{Name: x.name}, Dest{Vol: "v", Dir: x.dir}, x.names); got != x.want {
			t.Errorf("%+v: %q", x, got)
		}
	}
}

// Several jobs put backups directly in the same folder, which has other things in it too: each cleans up its own.
func TestDirect(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	s := &Service{vols: &fakeVols{{Pool: "a", Path: a}, {Pool: "b", Path: b}}}
	write(t, a+"/Photos/f", "f")
	write(t, a+"/Photos/ro/f", "f")
	_ = os.Chmod(a+"/Photos/ro", 0o500)
	defer os.Chmod(a+"/Photos/ro", 0o700)
	write(t, b+"/20200101-000000/f", "mine") // the name looks like a version but isn't
	write(t, b+"/20200101-000000"+suffix("1")+"/f", "mine")
	write(t, b+"/partial/f", "mine")
	write(t, b+"/"+marker, "other")
	d := Dest{Vol: "b"}
	last := map[string][]int64{}
	for range 4 {
		for _, j := range []Job{{ID: "1", Mode: "inc", Versions: 2}, {ID: "2", Mode: "mirror", Versions: 9}, {ID: "3", Mode: "full", Versions: 1}} {
			j.Srcs = []string{a + "/Photos"}
			r, err := s.copyTo(t.Context(), j, d, func(float64) {})
			if err != nil {
				t.Fatal(j.ID, err)
			}
			last[j.ID] = r.vers
		}
	}
	if len(last["1"]) != 2 || len(last["2"]) != 1 || len(last["3"]) != 1 {
		t.Error(last)
	}
	seen := map[string]bool{}
	for id, l := range last {
		for _, v := range l {
			if seen[folder(v)+suffix(id)] || read(filepath.Join(b, folder(v)+suffix(id), "Photos/ro/f")) != "f" || !owned(filepath.Join(b, folder(v)+suffix(id)), id) {
				t.Error(id, folder(v)+suffix(id))
			}
			seen[folder(v)+suffix(id)] = true
			defer os.Chmod(filepath.Join(b, folder(v)+suffix(id), "Photos/ro"), 0o700)
		}
	}
	if read(b+"/20200101-000000/f") != "mine" || read(b+"/partial/f") != "mine" || read(b+"/"+marker) != "other" {
		t.Error("touched other files")
	}
	if l, _ := os.ReadDir(b); len(l) != 8 || read(b+"/20200101-000000"+suffix("1")+"/f") != "mine" {
		t.Error(l)
	}
}

// original storage / time / content; after the storage is renamed or content changes, old versions can still be found and cleaned up.
func TestOrigins(t *testing.T) {
	a, b, c := t.TempDir(), t.TempDir(), t.TempDir()
	places := fakeVols{{Pool: "a", Path: a, Name: "Pool 1"}, {Pool: "c", Path: c, Name: "192.168.1.2 · share/bébé"}, {Pool: "b", Path: b, Name: "b"}}
	s := &Service{vols: &places}
	write(t, a+"/x/f", "1")
	write(t, c+"/x/f", "2")
	j := Job{ID: "1", Mode: "inc", Versions: 2, Srcs: []string{a + "/x", c + "/x"}}
	j.From = from(j.Srcs, nil, places)
	run := func() []int64 {
		t.Helper()
		r, err := s.copyTo(t.Context(), j, Dest{Vol: "b", Dir: "Backup"}, func(float64) {})
		if err != nil {
			t.Fatal(err)
		}
		return r.vers
	}
	root := b + "/Backup"
	at := func(o string, v int64) string { return filepath.Join(root, o, folder(v)+suffix("1")) }
	run()
	v := run()
	const net = "192.168.1.2 · share bébé"
	if len(v) != 2 || read(at("Pool 1", v[0])+"/x/f") != "1" || read(at(net, v[0])+"/x 2/f") != "2" {
		t.Fatal(v)
	}
	x, _ := os.Stat(at(net, v[0]) + "/x 2/f")
	y, _ := os.Stat(at(net, v[1]) + "/x 2/f")
	if !os.SameFile(x, y) {
		t.Error("copied again")
	}
	places[0].Name = "New name"
	j.Srcs = j.Srcs[:1]
	j.From = from(j.Srcs, j.From, places)
	if v = run(); len(v) != 2 || j.locate(root, v[1], "x 2") != at(net, v[1])+"/x 2" || j.locate(root, v[0], "x 2") != "" || read(at("Pool 1", v[0])+"/x/f") != "1" {
		t.Error("after edit", v)
	}
	if v = run(); len(v) != 2 {
		t.Error(v)
	}
	if _, err := os.Stat(root + "/" + net); err == nil {
		t.Error("empty folder left")
	}
	j.Mode = "mirror"
	write(t, a+"/x/f", "3")
	if v = run(); len(v) != 1 || read(at("Pool 1", v[0])+"/x/f") != "3" {
		t.Error("mirror", v)
	}
	// network storage that isn't mounted is an empty folder and can't be used for backup
	places[0].Kind = "smb"
	if _, err := s.copyTo(t.Context(), j, Dest{Vol: "b", Dir: "Backup"}, func(float64) {}); (mounted(a)) != (err == nil) {
		t.Error("unmounted source", err)
	}
	if l := j.versions(root); len(l) != 1 || read(at("Pool 1", l[0])+"/x/f") != "3" {
		t.Error("backup lost")
	}
}

func TestReach(t *testing.T) {
	net := []sharing.Volume{{Pool: "p", Path: "/proc", Kind: "onedrive"}, {Pool: "q", Path: "/mnt/backup-q", Kind: "onedrive"}}
	s := &Service{vols: &fakeVols{}, Net: func() []sharing.Volume { return net }}
	who := "me"
	s.Where = func(id string) (string, string, bool) {
		if id == "p" {
			return "me", "/Documents", false
		}
		return who, "", false
	}
	for dir, ok := range map[string]bool{"Documents/Photos/Backup": false, "Documents/Backup": true, "back": true} {
		if err := s.reach(&net[0], "/proc/Photos", []Dest{{Vol: "q", Dir: dir}}); (err == nil) != ok {
			t.Error(dir, err)
		}
	}
	who = "other"
	if err := s.reach(&net[0], "/proc/Photos", []Dest{{Vol: "q", Dir: "Documents/Photos"}}); err != nil {
		t.Error(err)
	}
}

// Version names don't follow the time zone; after changing the time zone, old versions keep their original time.
func TestFolderZone(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	time.Local = time.FixedZone("x", -5*3600)
	at := time.Date(2026, 12, 9, 4, 0, 0, 0, time.UTC).UnixMilli()
	if folder(at) != "20261209-040000" || stamps([]string{"20261209-040000" + ext})[0] != at {
		t.Error(folder(at))
	}
}
