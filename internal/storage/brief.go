package storage

import (
	"context"
	"fmt"
	"time"
)

// BriefPools and BriefDisks are for writing run reports; serial numbers are excluded.
func (s *Service) BriefPools(context.Context) any {
	out := []map[string]any{}
	l := s.Layout()
	if l == nil {
		return out
	}
	size := func(n uint64) string { return fmt.Sprintf("%.0f GB", float64(n)/1e9) }
	for _, p := range l.Pools {
		if p.Mount == "" || p.System && p.Mount != "/" {
			continue
		}
		m := map[string]any{"name": p.Name, "mount": p.Mount, "level": p.Level, "size": size(p.Size), "free": size(p.Free), "degraded": p.Degraded}
		if p.Action != "" {
			m["doing"] = p.Action
		}
		if p.Info != nil && p.Info.Scrub > 0 {
			m["last_check"], m["check_ok"] = time.UnixMilli(p.Info.Scrub).Format(time.DateOnly), p.Info.ScrubOK
		}
		out = append(out, m)
	}
	return out
}

func (s *Service) BriefDisks(context.Context) any {
	out := []map[string]any{}
	l := s.Layout()
	if l == nil {
		return out
	}
	for _, d := range l.Disks {
		m := map[string]any{"bay": d.Bay, "kind": d.Kind, "size": fmt.Sprintf("%.0f GB", float64(d.Size)/1e9), "system": d.System}
		if d.Temp > 0 {
			m["temp"] = d.Temp
		}
		if x := d.Smart; x != nil {
			m["health_score"], m["warning"], m["failed"], m["hours"] = x.Score, x.Warn, x.Failed, x.Hours
			if d.Kind == "NVMe" {
				m["life_left_percent"], m["written"] = x.Life, fmt.Sprintf("%.1f TB", float64(x.Written)/1e12)
			}
		}
		out = append(out, m)
	}
	return out
}
