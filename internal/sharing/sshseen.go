package sharing

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Finds each account's latest SSH login from the system log; the result is cached for a while, so opening the page does not trawl the log every time.

type seen struct {
	At   int64  // milliseconds
	From string // from which address
}

var sshSeen struct {
	mu   sync.Mutex
	key  string
	at   time.Time
	last map[string]seen
}

var accepted = regexp.MustCompile(`^(\d+)\.\d+ \S+ \S+: Accepted \S+ for (\S+) from (\S+) `)

// sshLogins returns the latest SSH login of these system accounts.
func sshLogins(ctx context.Context, accounts []string) map[string]seen {
	var names []string
	for _, a := range accounts {
		if a != "" && regexp.MustCompile(`^[a-z0-9_-]+$`).MatchString(a) {
			names = append(names, a)
		}
	}
	key := strings.Join(names, "|")
	sshSeen.mu.Lock()
	defer sshSeen.mu.Unlock()
	if key == sshSeen.key && time.Since(sshSeen.at) < 30*time.Second {
		return sshSeen.last
	}
	out := map[string]seen{}
	if len(names) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		b, _ := exec.CommandContext(ctx, "journalctl", "-u", "ssh", "-o", "short-unix", "-n", "500", "--no-pager", "-g", `^Accepted \S+ for (`+key+`) from `).Output()
		for l := range strings.Lines(string(b)) {
			m := accepted.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			sec, _ := strconv.ParseInt(m[1], 10, 64)
			if sec*1000 > out[m[2]].At {
				out[m[2]] = seen{sec * 1000, m[3]}
			}
		}
	}
	sshSeen.key, sshSeen.at, sshSeen.last = key, time.Now(), out
	return out
}
