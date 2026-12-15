package search

import (
	"testing"
	"time"
)

func TestPace(t *testing.T) {
	start := time.Unix(1000, 0)
	var recent []count
	add := func(after time.Duration, left int) float64 {
		recent = keep(recent, count{start.Add(after), left})
		return pace(recent)
	}
	if got := add(0, 1000); got != 0 {
		t.Errorf("one count: %v", got)
	}
	if got := add(10*time.Second, 997); got != 0 {
		t.Errorf("too short to say: %v", got)
	}
	if got := add(time.Minute, 980); got != 20 {
		t.Errorf("a minute: %v", got)
	}
	// only the last five minutes count
	add(6*time.Minute, 900)
	if got := add(11*time.Minute, 850); got != 10 {
		t.Errorf("window: %v", got)
	}
	if got := add(12*time.Minute, 2000); got != 0 {
		t.Errorf("new files found: %v", got)
	}
}
