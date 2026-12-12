package system

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"yesnas/internal/httpx"
)

// System status: the same items as in the welcome message when logging in to the server.
type stats struct {
	Load      float64 `json:"load"`      // 1-minute load average
	DiskUsed  uint64  `json:"diskUsed"`  // system drive / used bytes
	DiskTotal uint64  `json:"diskTotal"` // system drive / total bytes
	DiskFree  uint64  `json:"diskFree"`  // system drive / bytes ordinary programs can still use (excluding root's reserve)
	Mem       float64 `json:"mem"`       // memory used ratio 0–1
	Swap      float64 `json:"swap"`      // swap used ratio, -1 when there is no swap
	Temp      float64 `json:"temp"`      // CPU temperature °C, 0 when unreadable
	Procs     int     `json:"procs"`     // number of processes
}

func readStats() stats {
	var s stats
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		s.Load, _ = strconv.ParseFloat(strings.Fields(string(b))[0], 64)
	}
	var fs syscall.Statfs_t
	if syscall.Statfs("/", &fs) == nil {
		s.DiskTotal = fs.Blocks * uint64(fs.Bsize)
		s.DiskUsed = (fs.Blocks - fs.Bfree) * uint64(fs.Bsize)
		s.DiskFree = fs.Bavail * uint64(fs.Bsize)
	}
	mem := map[string]float64{}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		for l := range strings.Lines(string(b)) {
			if k, v, ok := strings.Cut(l, ":"); ok {
				mem[k], _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 64)
			}
		}
	}
	if t := mem["MemTotal"]; t > 0 {
		s.Mem = (t - mem["MemAvailable"]) / t
	}
	s.Swap = -1
	if t := mem["SwapTotal"]; t > 0 {
		s.Swap = (t - mem["SwapFree"]) / t
	}
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		name, _ := os.ReadFile(filepath.Join(d, "name"))
		if slices.Contains([]string{"coretemp", "k10temp", "zenpower", "cpu_thermal"}, strings.TrimSpace(string(name))) {
			b, _ := os.ReadFile(filepath.Join(d, "temp1_input"))
			v, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			s.Temp = v / 1000
			break
		}
	}
	if es, err := os.ReadDir("/proc"); err == nil {
		for _, e := range es {
			if _, err := strconv.Atoi(e.Name()); err == nil && e.IsDir() {
				s.Procs++
			}
		}
	}
	return s
}

func getStats(w http.ResponseWriter, _ *http.Request) { httpx.JSON(w, readStats()) }
