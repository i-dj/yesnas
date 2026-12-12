package metrics

import (
	"sync"
	"time"
)

// Range is the time range of a curve.
type Range string

const (
	Live Range = "live" // the last 60 seconds, one point per second
	Hour Range = "hour" // the last 1 hour, one point per minute
	Day  Range = "day"  // the last 24 hours, one point per 10 minutes
)

// ring is a fixed-length ring buffer; writing allocates no memory.
type ring struct {
	buf  []Sample
	next int
	full bool
}

func newRing(n int) *ring { return &ring{buf: make([]Sample, n)} }

func (r *ring) push(s Sample) {
	r.buf[r.next] = s
	r.next = (r.next + 1) % len(r.buf)
	r.full = r.full || r.next == 0
}

// list copies out in time order.
func (r *ring) list() []Sample {
	out := make([]Sample, 0, len(r.buf)+1)
	if r.full {
		out = append(out, r.buf[r.next:]...)
	}
	return append(out, r.buf[:r.next]...)
}

// History keeps three time ranges in memory, merging step by step from seconds to minutes to 10 minutes; queries do not touch the database.
type History struct {
	mu              sync.RWMutex
	live, hour, day *ring
	minute, ten     bucket
}

func NewHistory() *History {
	return &History{
		live: newRing(60), hour: newRing(60), day: newRing(144),
		minute: bucket{width: time.Minute.Milliseconds()},
		ten:    bucket{width: (10 * time.Minute).Milliseconds()},
	}
}

// Add records one second's sample; when a full minute is reached, it returns that minute's average, for persisting.
func (h *History) Add(s Sample) (minute Sample, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.live.push(s)
	if minute, ok = h.minute.add(s); ok {
		h.addMinute(minute)
	}
	return minute, ok
}

// Restore rebuilds the curves from the minute data in the database, so there is no gap after a restart.
func (h *History) Restore(minutes []Sample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range minutes {
		h.addMinute(m)
	}
}

func (h *History) addMinute(m Sample) {
	h.hour.push(m)
	if ten, ok := h.ten.add(m); ok {
		h.day.push(ten)
	}
}

// List returns a curve; for an unknown range it returns false. Old points before the range (left over from downtime) are dropped, and the not yet full last segment is appended.
func (h *History) List(r Range, now time.Time) ([]Sample, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []Sample
	var span time.Duration
	var open *bucket
	switch r {
	case Live:
		out, span = h.live.list(), time.Minute+5*time.Second
	case Hour:
		out, span, open = h.hour.list(), time.Hour, &h.minute
	case Day:
		out, span, open = h.day.list(), 24*time.Hour, &h.ten
	default:
		return nil, false
	}
	if open != nil {
		if s, ok := open.mean(); ok {
			out = append(out, s)
		}
	}
	oldest := now.Add(-span).UnixMilli()
	for len(out) > 0 && out[0].T < oldest {
		out = out[1:]
	}
	return out, true
}
