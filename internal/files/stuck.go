package files

import (
	"os"
	"strings"
	"sync"
	"time"
)

// Lists across folders (starred, recent, shared) stat every item. When network storage stops answering, each stat hangs
// and the list waits the full three seconds of soon every time the page opens. stuck remembers such storage for a
// minute and skips its items at once; local drives are never skipped, since a sleeping drive only needs to spin up.

const stuckFor = time.Minute

var stuck = struct {
	sync.Mutex
	until map[string]time.Time // mount point → skip its items until then
}{until: map[string]time.Time{}}

// network file systems, whose stat can hang when the other side is gone
var netFS = map[string]bool{"cifs": true, "smb3": true, "nfs": true, "nfs4": true, "fuse.rclone": true, "fuse.sshfs": true, "9p": true}

type mount struct{ dir, fs string }

func netMounts() []mount {
	b, _ := os.ReadFile("/proc/self/mounts")
	return parseMounts(string(b))
}

var unescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func parseMounts(text string) []mount {
	var out []mount
	for line := range strings.Lines(text) {
		f := strings.Fields(line)
		if len(f) >= 3 && netFS[f[2]] {
			out = append(out, mount{unescape.Replace(f[1]), f[2]})
		}
	}
	return out
}

// mountOf is the network storage path is on; empty when it is local.
func mountOf(list []mount, path string) string {
	best := ""
	for _, m := range list {
		if (path == m.dir || strings.HasPrefix(path, strings.TrimSuffix(m.dir, "/")+"/")) && len(m.dir) > len(best) {
			best = m.dir
		}
	}
	return best
}

// soonPaths is soon for paths: items on network storage that just didn't answer are skipped, and storage that doesn't answer now is remembered.
func soonPaths[B any](paths []string, f func(string) (B, error)) []B {
	list := netMounts()
	now := time.Now()
	stuck.Lock()
	ask := make([]string, 0, len(paths))
	for _, p := range paths {
		if m := mountOf(list, p); m == "" || !now.Before(stuck.until[m]) {
			ask = append(ask, p)
		}
	}
	stuck.Unlock()
	var mu sync.Mutex
	done := map[string]bool{}
	out := soon(ask, func(p string) (B, error) {
		v, err := f(p)
		mu.Lock()
		done[p] = true
		mu.Unlock()
		return v, err
	})
	mu.Lock()
	defer mu.Unlock()
	stuck.Lock()
	defer stuck.Unlock()
	for _, p := range ask {
		if m := mountOf(list, p); m != "" && !done[p] {
			stuck.until[m] = time.Now().Add(stuckFor)
		}
	}
	return out
}
