package snaps

import (
	"testing"
	"time"
)

func TestWeekday(t *testing.T) {
	now := time.Date(2026, 12, 9, 2, 0, 0, 0, time.FixedZone("CST", 8*3600)) // Wednesday
	for day, want := range map[int]int{0: 7, 1: 7, 2: 8, 3: 2, 6: 5, 7: 6} {
		if got := previous(Policy{Every: "week", At: "03:00", Weekday: day}, now); got.Day() != want || got.Hour() != 3 {
			t.Error(day, got)
		}
	}
}
