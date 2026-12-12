package search

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"yesnas/internal/host"
	"yesnas/internal/tasks"
)

// hold is why nothing is recognized now; empty means recognition is allowed.
func (s *Service) hold() string {
	p := s.prefs()
	return tasks.Hold(p.Off, p.When, host.Zone(), time.Now(), s.tasks.Idle())
}

// Used is the total CPU time used by the recognition service, 0 when not running.
func (s *Service) Used() time.Duration {
	l, _ := filepath.Glob("/sys/fs/cgroup/user.slice/user-*.slice/user@*.service/app.slice/" + unit + "/cpu.stat")
	if len(l) == 0 {
		return 0
	}
	b, _ := os.ReadFile(l[0])
	var us int64
	_, _ = fmt.Sscanf(string(b), "usage_usec %d", &us)
	return time.Duration(us) * time.Microsecond
}
