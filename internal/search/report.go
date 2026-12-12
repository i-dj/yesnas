package search

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"yesnas/internal/tasks"
)

const (
	source = "Smart recognition"
	many   = 20 // a few new images now and then are not listed as a task
)

// report puts the progress of model download and image recognition into background tasks.
func (s *Service) report(ctx context.Context) {
	on := false
	var from time.Time // speed is calculated from when it started and how much was left
	var first int
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
		case <-time.After(5 * time.Second):
		}
		p := s.prefs()
		if p.Model == "" {
			continue
		}
		list, err := s.models(ctx)
		i := slices.IndexFunc(list, func(m model) bool { return m.ID == p.Model })
		var running []tasks.Progress
		fetched, done, left := false, 0, 0
		if err == nil && i >= 0 {
			m := list[i]
			fetched = m.Downloaded
			if g := m.Progress; !m.Downloaded && g != nil && g.State == "downloading" && g.Total > 0 {
				running = append(running, tasks.Progress{Key: "model", Name: "Download recognition model", Detail: fmt.Sprintf("%.1f GB total", float64(m.Size)/1000), Pct: float64(g.Done) / float64(g.Total) * 100})
			}
		}
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE vec IS NOT NULL), count(*) FILTER (WHERE todo = 2) FROM search`).Scan(&done, &left); err != nil {
			if ctx.Err() == nil {
				slog.Warn("search report", "err", err)
			}
			continue
		}
		on = fetched && left > 0 && (on || left >= many)
		hold := s.hold()
		if !on || hold != "" {
			from = time.Time{}
		}
		if on {
			if hold == "" && (from.IsZero() || left > first) {
				from, first = time.Now(), left
			}
			wait := int64(-1)
			if n := first - left; hold == "" && n >= 5 {
				wait = int64(time.Since(from).Seconds() / float64(n) * float64(left))
			}
			running = append(running, tasks.Progress{Key: "look", Name: "Recognize photos and videos", Detail: fmt.Sprintf("%d recognized, %d left", done, left), Pct: float64(done) / float64(done+left) * 100, Left: wait, Ref: "look", Paused: hold != "", Wait: hold, Off: p.Off, When: p.When})
		}
		s.tasks.Track(source, running, func(key string, _ int64) error {
			if key == "model" && fetched || key == "look" && left == 0 {
				return nil
			}
			return tasks.ErrGone // the service stopped; listed again when it runs again
		})
	}
}
