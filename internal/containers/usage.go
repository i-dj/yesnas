package containers

import (
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type cpuMark struct {
	usec   uint64
	rx, tx uint64
	at     time.Time
}

// meter reads cgroup v2 directly, which is much lighter than calling docker stats for each container.
type meter struct{ last map[string]cpuMark }

// read returns the usage of each running container; a container that just appeared has no baseline to compare against, so its CPU is 0.
func (m *meter) read(list []Container, now time.Time) map[string]Usage {
	marks, out := make(map[string]cpuMark, len(list)), make(map[string]Usage, len(list))
	for _, c := range list {
		if !c.Running() {
			continue
		}
		dir := "/sys/fs/cgroup/system.slice/docker-" + c.ID + ".scope/"
		usec, ok := cpuUsec(dir + "cpu.stat")
		if !ok {
			continue
		}
		var u Usage
		if prev, seen := m.last[c.ID]; seen && usec >= prev.usec && now.After(prev.at) {
			share := float64(usec-prev.usec) / float64(now.Sub(prev.at).Microseconds()) / float64(runtime.NumCPU())
			u.CPU = math.Round(share*1000) / 10
		}
		u.Mem = memory(dir)
		rx, tx := traffic(c.pid)
		if prev, seen := m.last[c.ID]; seen && rx >= prev.rx && tx >= prev.tx && now.After(prev.at) {
			secs := now.Sub(prev.at).Seconds()
			u.Rx, u.Tx = math.Round(float64(rx-prev.rx)/secs), math.Round(float64(tx-prev.tx)/secs)
		}
		marks[c.ID], out[c.ID] = cpuMark{usec, rx, tx, now}, u
	}
	m.last = marks
	return out
}

// traffic is the bytes sent and received by the container's own network interface; for containers sharing the host's network it is the whole machine's traffic.
func traffic(pid int) (rx, tx uint64) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/net/dev")
	if err != nil {
		return 0, 0
	}
	for l := range strings.Lines(string(b)) {
		name, rest, ok := strings.Cut(l, ":")
		if w := strings.Fields(rest); ok && len(w) > 8 && strings.TrimSpace(name) != "lo" {
			in, _ := strconv.ParseUint(w[0], 10, 64)
			out, _ := strconv.ParseUint(w[8], 10, 64)
			rx, tx = rx+in, tx+out
		}
	}
	return rx, tx
}

// memory uses the same calculation as docker stats: file cache that can be reclaimed at any time is not counted.
func memory(dir string) uint64 {
	b, _ := os.ReadFile(dir + "memory.current")
	total, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	stat, _ := os.ReadFile(dir + "memory.stat")
	_, rest, _ := strings.Cut(string(stat), "\ninactive_file ")
	line, _, _ := strings.Cut(rest, "\n")
	cache, _ := strconv.ParseUint(line, 10, 64)
	return total - min(cache, total)
}

func cpuUsec(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	n, err := strconv.ParseUint(strings.TrimPrefix(line, "usage_usec "), 10, 64)
	return n, err == nil
}
