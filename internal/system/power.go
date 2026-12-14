package system

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"yesnas/internal/events"
)

// The next boot tells from a small file how the NAS stopped. While running, the time is written every minute;
// when the system shuts down normally (from the web page, the command line or the power button) the kind and time are added.
// Without them the NAS stopped without warning: power cut, crash or held power button.

// asked is how long a restart or shutdown from the web page covers the stop after it; that one already has its own entry.
const asked = 10 * time.Minute

type power struct {
	Beat  int64  `json:"beat"`            // last time it was known to be running, Unix milliseconds
	Clean string `json:"clean,omitempty"` // reboot or poweroff when it stopped normally
	At    int64  `json:"at,omitempty"`    // when it stopped normally
	Asked int64  `json:"asked,omitempty"` // when a restart or shutdown was requested from the web page
}

func (s *Service) readPower() (p power, ok bool) {
	b, err := os.ReadFile(s.Power)
	return p, err == nil && json.Unmarshal(b, &p) == nil
}

// writePower replaces the file in one step and flushes it to disk, since the power may go right after.
func (s *Service) writePower(p power) {
	b, _ := json.Marshal(p)
	tmp := s.Power + ".new"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() == nil && err == nil {
		_ = os.Rename(tmp, s.Power)
	}
}

// lastStop records how the NAS stopped before this boot; booted calls it once, before "NAS started".
func (s *Service) lastStop(p power) {
	switch {
	case p.Clean != "" && (p.Asked == 0 || p.At-p.Asked > asked.Milliseconds() || p.At < p.Asked):
		msg := "NAS shut down"
		if p.Clean == "reboot" {
			msg = "NAS restarted"
		}
		s.rec.RecordAt(p.At, events.Info, source, msg)
	case p.Clean == "" && p.Beat > 0:
		s.rec.RecordAt(p.Beat, events.Warn, source, "The NAS stopped without shutting down. It may have lost power, crashed or been forced off")
	}
}

// keepPower writes the time every minute while running, and how the system stops when it shuts down.
func (s *Service) keepPower(ctx context.Context, boot bool) {
	if s.Power == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.Power), 0o700)
	last, _ := s.readPower() // after boot, booted has already recorded how it stopped
	now := power{Beat: time.Now().UnixMilli()}
	if !boot && last.Clean == "" {
		now.Asked = last.Asked // only this program restarted; a restart asked from the web page may still be coming
	}
	s.writePower(now)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			p, _ := s.readPower()
			p.Beat = time.Now().UnixMilli()
			s.writePower(p)
		case <-ctx.Done():
			if kind := stopping(); kind != "" {
				p, _ := s.readPower()
				p.Beat, p.Clean, p.At = time.Now().UnixMilli(), kind, time.Now().UnixMilli()
				s.writePower(p)
			}
			return
		}
	}
}

// askedStop notes a restart or shutdown requested from the web page.
func (s *Service) askedStop() {
	if s.Power == "" {
		return
	}
	p, _ := s.readPower()
	p.Asked = time.Now().UnixMilli()
	s.writePower(p)
}

// stopping is reboot or poweroff while the whole system is shutting down; empty when only this program stops.
func stopping() string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	state, _ := exec.CommandContext(ctx, "systemctl", "is-system-running").Output()
	if strings.TrimSpace(string(state)) != "stopping" {
		return ""
	}
	jobs, _ := exec.CommandContext(ctx, "systemctl", "list-jobs", "--no-legend", "--no-pager").Output()
	return stopKind(string(jobs))
}

func stopKind(jobs string) string {
	if strings.Contains(jobs, "reboot.target") || strings.Contains(jobs, "kexec.target") || strings.Contains(jobs, "soft-reboot.target") {
		return "reboot"
	}
	return "poweroff"
}
