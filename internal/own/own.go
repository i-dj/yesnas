// Package own records the system files YesNAS changed itself, so intrusion detection does not treat them as suspicious changes. Used only in the root component.
package own

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Watched is the files to watch for changes; those with * are a group
var Watched = []string{
	"/etc/sudoers", "/etc/sudoers.d/*",
	"/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d/*",
	"/root/.ssh/authorized_keys", "/root/.ssh/authorized_keys2", "/home/*/.ssh/authorized_keys", "/home/*/.ssh/authorized_keys2",
	"/etc/crontab", "/etc/cron.d/*", "/var/spool/cron/crontabs/*",
	"/etc/ld.so.preload", "/etc/rc.local",
	"/etc/systemd/system/*.service", "/etc/systemd/system/*.timer",
	"/etc/pam.d/common-auth", "/etc/pam.d/sshd", "/etc/pam.d/sudo",
}

const (
	file = "/var/lib/yesnas/own.json"
	// during an operation that takes too long, someone else may happen to change the file too, so not all count as one's own
	soon = time.Minute
)

var mu sync.Mutex

// Match says path is a file that intrusion detection watches.
func Match(path string) bool {
	for _, g := range Watched {
		if ok, _ := filepath.Match(g, path); ok {
			return true
		}
	}
	return false
}

// Files is all the files to watch now, with content digests.
func Files() map[string]string {
	out := map[string]string{}
	for _, g := range Watched {
		list, _ := filepath.Glob(g)
		for _, p := range list {
			if d := Digest(p); d != "" {
				out[p] = d
			}
		}
	}
	return out
}

// Digest is a digest of file content; for a link it records where it points, for a too-large file only the size, and empty if missing.
func Digest(p string) string {
	i, err := os.Lstat(p)
	switch {
	case err != nil || i.IsDir():
		return ""
	case i.Mode()&os.ModeSymlink != 0:
		t, _ := os.Readlink(p)
		return "-> " + t
	case !i.Mode().IsRegular():
		return ""
	case i.Size() > 4<<20:
		return "size " + strconv.FormatInt(i.Size(), 10)
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func load() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func save(m map[string]string) {
	b, _ := json.Marshal(m)
	if os.WriteFile(file+".new", b, 0o600) == nil {
		_ = os.Rename(file+".new", file)
	}
}

// Wrote is called after writing or deleting a file itself, and records what it looks like now.
func Wrote(paths ...string) {
	mu.Lock()
	defer mu.Unlock()
	m := load()
	changed := false
	for _, p := range paths {
		if d := Digest(p); Match(p) && (m[p] != d || d == "") {
			m[p], changed = d, true
		}
	}
	if changed {
		save(m)
	}
}

// Track is called before one's own operation starts, and the function it returns is called after it is done: everything that changed in between counts as one's own change.
func Track() func() {
	before, start := Files(), time.Now()
	return func() {
		if time.Since(start) > soon {
			return
		}
		after := Files()
		var list []string
		for p, d := range after {
			if before[p] != d {
				list = append(list, p)
			}
		}
		for p := range before {
			if _, ok := after[p]; !ok {
				list = append(list, p)
			}
		}
		if len(list) > 0 {
			Wrote(list...)
		}
	}
}

// Current is the files whose present state is the same as when one's own change finished, including those one deleted.
func Current(now map[string]string) map[string]bool {
	mu.Lock()
	m := load()
	mu.Unlock()
	out := map[string]bool{}
	for p, d := range maps.All(m) {
		if now[p] == d {
			out[p] = true
		}
	}
	return out
}
