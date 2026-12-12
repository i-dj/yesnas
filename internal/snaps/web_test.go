package snaps

import (
	"slices"
	"testing"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/storage"
)

type book struct{ log, tasks []string }

func (b *book) Layout() *storage.Layout {
	return &storage.Layout{Pools: []storage.Pool{{ID: "a", Name: "Pool"}}}
}
func (b *book) Record(_ events.Level, _, msg string)            { b.log = append(b.log, msg) }
func (b *book) RecordAt(_ int64, _ events.Level, _, msg string) { b.log = append(b.log, msg) }
func (b *book) BeginProgress(_, _, _ string) (func(float64), func(error)) {
	return nil, nil
}
func (b *book) Log(_, _, name, _ string, _ int64, err error, _ int) {
	if err != nil {
		name += ": " + err.Error()
	}
	b.tasks = append(b.tasks, name)
}

func TestReview(t *testing.T) {
	b, now := &book{}, time.Now()
	s := &Service{disks: b, rec: b, tasks: b}
	at := func(ago time.Duration, auto bool) Snap { return Snap{T: now.Add(-ago).UnixMilli(), Auto: auto} }
	p := Pool{Snaps: []Snap{at(time.Minute, true), at(2*time.Minute, false), at(48*time.Hour, true)}}
	seen := map[string]noted{}
	see := func() bool { return s.review(map[string]Pool{"a": p}, seen, now) }
	if !see() || see() {
		t.Fatal("want one change, then none")
	}
	p.Error = "Automatic snapshot failed: full"
	if !see() || see() {
		t.Fatal("want the failure once")
	}
	p.Error, p.Snaps = "", append([]Snap{at(0, true)}, p.Snaps...)
	see()
	if want := []string{"Took an automatic snapshot of Pool", "Automatic snapshot of Pool failed: full", "Took an automatic snapshot of Pool"}; !slices.Equal(b.log, want) {
		t.Fatalf("log %q", b.log)
	}
	if want := []string{"Automatic snapshot of Pool", "Automatic snapshot of Pool: full", "Automatic snapshot of Pool"}; !slices.Equal(b.tasks, want) {
		t.Fatalf("tasks %q", b.tasks)
	}
}
