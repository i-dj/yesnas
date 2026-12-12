package space

import (
	"testing"
	"time"
)

func TestCleanKind(t *testing.T) {
	old, fresh := 100*24*time.Hour, time.Hour
	for _, c := range []struct {
		name string
		age  time.Duration
		want string
	}{
		{".DS_Store", fresh, "junk"},
		{"Thumbs.db", fresh, "junk"},
		{"Setup.EXE", old, "installers"},
		{"Setup.exe", fresh, ""},
		{"ubuntu.iso", old, ""},
		{"movie.mkv.part", 4 * 24 * time.Hour, "partial"},
		{"movie.mkv.part", fresh, ""},
		{"photo.jpg", old, ""},
	} {
		if got := cleanKind(c.name, c.age); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
