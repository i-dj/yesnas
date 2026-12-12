package tasks

import (
	"context"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/host"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
	"yesnas/internal/metrics"
)

// when to run, empty means any time; at: plus milliseconds means start at that time and never stop after.
const (
	Night = "night"
	Idle  = "idle"
)

const (
	dusk, dawn = 23, 7 // which hours count as night

	look    = 10 * time.Second // how often to check whether it is busy
	busyCPU = 20               // how much CPU other programs use to count as busy, %
	busyNet = 20               // someone is watching video or downloading, Mbps
)

// ValidWhen says whether the option exists.
func ValidWhen(when string) bool {
	_, ok := startAt(when)
	return ok || slices.Contains([]string{"", Night, Idle}, when)
}

func startAt(when string) (time.Time, bool) {
	ms, ok := strings.CutPrefix(when, "at:")
	n, err := strconv.ParseInt(ms, 10, 64)
	return time.UnixMilli(n), ok && err == nil && n > 0
}

// Hold is why it is not running now; empty means it can run. zone is the server's time zone.
func Hold(off bool, when, zone string, now time.Time, idle bool) string {
	if loc, err := time.LoadLocation(zone); err == nil && zone != "" {
		now = now.In(loc)
	}
	at, set := startAt(when)
	switch h := now.Hour(); {
	case off:
		return "Paused"
	case when == Night && h >= dawn && h < dusk:
		return "Waiting for night"
	case when == Idle && !idle:
		return "Waiting until idle"
	case set && now.Before(at):
		return "Waiting until " + at.In(now.Location()).Format("15:04")
	}
	return ""
}

// load remembers whether the NAS is busy: 2 quiet minutes count as idle, and two busy readings in a row make it yield.
type load struct {
	idle      bool
	calm, hot int
}

func (l *load) add(busy bool) {
	if busy {
		l.hot, l.calm = l.hot+1, 0
	} else {
		l.calm, l.hot = l.calm+1, 0
	}
	l.idle = l.idle && l.hot < 2 || l.calm >= 12
}

// Idle says the NAS is idle now.
func (s *Service) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load.idle
}

// Run watches whether the NAS is busy and stops or resumes tasks when their time comes.
func (s *Service) Run(ctx context.Context) error {
	r := metrics.NewReader("/")
	tick := time.NewTicker(look)
	defer tick.Stop()
	var last time.Duration
	var at time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now := time.Now()
		m, ok := r.Read(now)
		var used time.Duration
		if s.Own != nil {
			used = s.Own()
		}
		own := 100 * float64(used-last) / float64(now.Sub(at)) / float64(runtime.NumCPU())
		ok = ok && !at.IsZero() && (last > 0 || used == 0) && used >= last // the recognition service just started or restarted; compare next time
		last, at = used, now
		s.mu.Lock()
		if ok {
			s.load.add(float64(m.CPU)-own > busyCPU || m.Up > busyNet && !s.sending())
		}
		s.review()
		s.mu.Unlock()
	}
}

// sending means a task is itself uploading, in which case network busyness does not count as others using it. The lock must be held first.
func (s *Service) sending() bool {
	return slices.ContainsFunc(s.list, func(t Task) bool { return t.gate != nil && t.gate.sends && t.gate.hold == nil })
}

// review stops or resumes tasks whose time has come. The lock must be held first.
func (s *Service) review() {
	changed := false
	for i := range s.list {
		if t := &s.list[i]; t.gate != nil && t.gate.why() != t.Wait {
			t.gate.apply(t)
			changed = true
		}
	}
	if changed {
		s.publish()
	}
}

// serveWait tells the web page whether to wait now: uploads are paused by the web page itself.
func (s *Service) serveWait(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, map[string]string{"wait": i18n.R(r, Hold(false, r.URL.Query().Get("when"), host.Zone(), time.Now(), s.Idle()))})
}
