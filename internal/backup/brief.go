package backup

import (
	"context"
	"time"
)

// Brief is the recent result of each backup job, used for writing the status report.
func (s *Service) Brief(context.Context) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, j := range s.list {
		week, fails := 0, 0
		for _, r := range j.Runs {
			if time.Since(time.UnixMilli(r.Time)) < 7*24*time.Hour {
				week++
				if r.State == "fail" {
					fails++
				}
			}
		}
		to := []map[string]any{}
		for _, d := range j.Dests {
			m := map[string]any{"to": d.Name, "state": d.State, "note": d.Note, "versions": len(d.Vers)}
			if d.Good > 0 {
				m["last_success"] = time.UnixMilli(d.Good).Format("2006-01-02 15:04")
			}
			to = append(to, m)
		}
		// keep only the latest 30 execution records; a frequently running job covers less than a week
		out = append(out, map[string]any{"name": j.Name, "schedule": j.Schedule, "paused": j.Paused, "recent_runs": week, "recent_failures": fails, "destinations": to})
	}
	return out
}
