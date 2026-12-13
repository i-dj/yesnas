package security

import (
	"context"
	"slices"

	"yesnas/internal/events"
)

// missing is which of the protections that cost nothing in daily use are off: login protection, ransomware protection,
// intrusion detection and automatic security patches. A new system starts with them on.
func (s *Service) missing(ctx context.Context) []string {
	s.mu.Lock()
	ransom, monitor := s.st.Ransom, s.st.Monitor
	s.mu.Unlock()
	var out []string
	if s.Guarded == nil || !s.Guarded() {
		out = append(out, "guard")
	}
	if !ransom {
		out = append(out, "ransom")
	}
	if !monitor {
		out = append(out, "monitor")
	}
	if c := checkAutoUpdate(ctx); c.ID != "" && c.Level != "ok" {
		out = append(out, "auto-update")
	}
	return out
}

// Recommend turns on the recommended protections that are off, and with restrict also limits internet access to the
// ports allowed (the admin page and website by default). It goes on past a failure and returns the first one.
func (s *Service) Recommend(ctx context.Context, restrict bool) error {
	var first error
	done := 0
	for _, id := range s.missing(ctx) {
		if err := s.fix(ctx, id); err != nil {
			first = cmpErr(first, err)
			continue
		}
		done++
	}
	s.mu.Lock()
	outside, open := s.st.Outside, slices.Clone(s.st.Open)
	s.mu.Unlock()
	if restrict && !outside {
		if open == nil {
			open = defaultOpen()
		}
		if err := s.saveOutside(ctx, true, open); err != nil {
			first = cmpErr(first, err)
		} else {
			done++
		}
	}
	if done > 0 {
		s.rec.Record(events.OK, source, "Turned on the recommended protections")
	}
	return first
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
