package snaps

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExpiredKeepsNewest(t *testing.T) {
	now := time.Now()
	old := func(days int) int64 { return now.AddDate(0, 0, -days).UnixMilli() }
	d := meta{Policy: Policy{Keep: 7}, Snaps: []Snap{
		{ID: "a", Auto: true, T: old(30)},
		{ID: "b", Auto: true, T: old(20)},
		{ID: "c", Auto: false, T: old(40)},
		{ID: "d", Auto: true, Locked: true, T: old(50)},
	}}
	// the clock jumped forward a year: everything expires except the newest automatic snapshot, locked ones and manual ones
	got := expired(d, now.AddDate(1, 0, 0))
	if len(got) != 1 || got[0] != "a" {
		t.Fatalf("expired = %v, want [a]", got)
	}
}

func TestPreviousHourHalfZone(t *testing.T) {
	loc := time.FixedZone("IST", 5*3600+1800)
	now := time.Date(2026, 12, 10, 14, 50, 0, 0, loc)
	got := previous(Policy{Every: "hour"}, now)
	if got.Hour() != 14 || got.Minute() != 0 {
		t.Fatalf("previous = %v, want 14:00 local", got)
	}
}

func TestParentsCopyMode(t *testing.T) {
	root, from := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(from, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(from, "a"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := parents(root, from, "a/b"); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]os.FileMode{"a": 0o750, "a/b": 0o700} {
		i, err := os.Stat(filepath.Join(root, dir))
		if err != nil || i.Mode().Perm() != want {
			t.Fatalf("%s: %v %v, want %v", dir, i.Mode().Perm(), err, want)
		}
	}
	if sub, err := subvolume(root, "a"); err != nil || sub {
		t.Fatalf("subvolume(a) = %v %v, want false", sub, err)
	}
}
