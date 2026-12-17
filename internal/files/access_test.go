package files

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// what a member may open is decided by auth.CheckPath and others, tested there; this is the rest, as an admin
func TestAccessTo(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(p string) string { return filepath.Join(root, p) }
	for _, p := range []string{"people/ann", "docker", "photos/trip", "locked", "fixed", trashName + "/1", systemHome + "/db"} {
		if err := os.MkdirAll(at(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put(t, at("photos/a.jpg"), "x")
	for p, mode := range map[string]os.FileMode{"locked": 0, "fixed": 0o555} {
		if err := os.Chmod(at(p), mode); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(at(p), 0o755)
	}
	for from, to := range map[string]string{"link": at("photos"), "saved": at(systemHome), "dead": at("nothing")} {
		if err := os.Symlink(to, at(from)); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{shares: fakeShares{root}, personal: personal{Dir: at("people")}, SystemDirs: func() []string { return []string{at("docker"), at("gone"), ""} }}
	own := os.Getuid() != 0 // root may open everything
	for _, c := range []struct {
		path        string
		real        string
		read, write bool
		err         error
	}{
		{at("photos"), at("photos"), true, true, nil},
		{at("photos/../photos/"), at("photos"), true, true, nil},
		{at("link/trip"), at("photos/trip"), true, true, nil},
		{at("fixed"), at("fixed"), true, !own, nil},
		{at("locked"), at("locked"), !own, !own, nil},
		{at(trashName + "/1"), at(trashName + "/1"), false, false, nil},
		{at("saved/db"), at(systemHome + "/db"), false, false, nil},
		{at("photos/a.jpg"), "", false, false, ErrNoFolder},
		{at("dead"), "", false, false, ErrNoFolder},
		{at("nothing"), "", false, false, ErrNoFolder},
		{"photos", "", false, false, ErrPath},
		{"", "", false, false, ErrPath},
	} {
		got, err := s.AccessTo(context.Background(), c.path)
		if !errors.Is(err, c.err) || err == nil && (got.Path != c.real || got.Read != c.read || got.Write != c.write) || len(got.Skip) != 0 || got.Skip == nil {
			t.Errorf("%s: %+v %v", c.path, got, err)
		}
	}
	// the folders Files hides are named, so a scan of the whole storage can leave them out
	got, err := s.AccessTo(context.Background(), root)
	if err != nil || !got.Read || !slices.Equal(got.Skip, []string{at("people"), at("docker")}) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestMounted(t *testing.T) {
	if !mounted("/proc") || mounted("/proc/self") || mounted(t.TempDir()) {
		t.Error("mount points")
	}
}
