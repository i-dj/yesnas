package search

import (
	"context"
	"testing"
	"time"
)

// Faces are listed from 20 photos on until the last one, and the app may be away for a moment without the task going away.
func TestFaceWork(t *testing.T) {
	var f faceWork
	done, left, pace, ok := 100, 5, 60.0, true
	ask := func(context.Context) (int, int, float64, bool) { return done, left, pace, ok }
	read := func(want bool) {
		t.Helper()
		if f.read(t.Context(), ask); f.on != want {
			t.Error(f, want)
		}
	}
	read(false)
	left = 300
	read(true)
	if p := f.progress("", prefs{}); p.Pct != 25 || p.Left != 300 || p.Paused || p.Off || p.Detail != "300 items left" {
		t.Error(p)
	}
	if p := f.progress("Paused", prefs{NoFaces: true}); p.Left != -1 || !p.Paused || !p.Off {
		t.Error(p)
	}
	left = 5
	read(true)
	ok = false
	read(true)
	f.at = time.Now().Add(-2 * time.Minute)
	if read(false); f.ok {
		t.Error("still known")
	}
	left, ok = 0, true
	if read(false); !f.ok {
		t.Error("done, but not known")
	}
}
