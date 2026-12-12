package security

import (
	"testing"
	"time"
)

func TestNextScan(t *testing.T) {
	loc := time.Local
	wed := time.Date(2026, 12, 9, 12, 0, 0, 0, loc) // Wednesday
	if !nextScan(Virus{On: true, Every: "manual"}, wed).IsZero() || !nextScan(Virus{Every: "week"}, wed).IsZero() {
		t.Fatal("manual or off")
	}
	if n := nextScan(Virus{On: true, Every: "day"}, wed); !n.Equal(time.Date(2026, 12, 10, 3, 0, 0, 0, loc)) {
		t.Fatal("day", n)
	}
	if n := nextScan(Virus{On: true, Every: "week"}, wed); !n.Equal(time.Date(2026, 12, 13, 3, 0, 0, 0, loc)) {
		t.Fatal("week", n)
	}
	// last scanned Sunday at 3, the next is next Sunday
	last := &Scan{Start: time.Date(2026, 12, 13, 3, 0, 5, 0, loc).UnixMilli()}
	if n := nextScan(Virus{On: true, Every: "week", Last: last}, wed); !n.Equal(time.Date(2026, 12, 20, 3, 0, 0, 0, loc)) {
		t.Fatal("after last", n)
	}
}
