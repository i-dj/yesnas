// Package host provides basic information about this machine.
package host

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/httpx"
)

const (
	topic   = "host"
	refresh = 5 * time.Minute // the host name and addresses change occasionally
)

type Info struct {
	Name     string  `json:"name"`
	OS       string  `json:"os"`
	Kernel   string  `json:"kernel"`
	CPU      string  `json:"cpu"`
	Cores    int     `json:"cores"`
	MemTotal float64 `json:"memTotal"` // GiB
	IP       string  `json:"ip"`
	BootAt   int64   `json:"bootAt"` // Unix milliseconds
	Zone     string  `json:"zone"`   // time zone, such as Asia/Shanghai
	Version  string  `json:"version"`
	Update   string  `json:"update"`   // the YesNAS version it can be updated to; empty means already latest
	Required bool    `json:"required"` // the current version is too old and must be updated
}

type Publisher interface{ Publish(topic string, v any) }

type Service struct {
	version string
	pub     Publisher
	wake    chan struct{}
	// Release tells whether there is a new version; set it before Run. Refresh is called when a new version is found, so the top bar shows it right away
	Release func() (version string, required bool)
}

func New(version string, p Publisher) *Service {
	return &Service{version: version, pub: p, wake: make(chan struct{}, 1)}
}

// Refresh rereads immediately; used when the device name or time zone changes.
func (s *Service) Refresh() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/host", func(w http.ResponseWriter, _ *http.Request) { httpx.JSON(w, s.info()) })
}

func (s *Service) Run(ctx context.Context) error {
	tick := time.NewTicker(refresh)
	defer tick.Stop()
	for {
		s.pub.Publish(topic, s.info())
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case <-s.wake:
		}
	}
}

func (s *Service) info() Info {
	name, _ := os.Hostname()
	kernel, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	memKiB, _ := strconv.ParseFloat(strings.TrimSuffix(lookup("/proc/meminfo", "MemTotal:"), " kB"), 64)
	boot, _ := strconv.ParseInt(lookup("/proc/stat", "btime "), 10, 64)
	info := Info{
		Name:     name,
		OS:       strings.Trim(lookup("/etc/os-release", "PRETTY_NAME="), `"`),
		Kernel:   strings.TrimSpace(string(kernel)),
		CPU:      strings.TrimLeft(lookup("/proc/cpuinfo", "model name"), "\t: "),
		Cores:    runtime.NumCPU(),
		MemTotal: memKiB / (1 << 20),
		IP:       primaryIP(),
		BootAt:   boot * 1000,
		Zone:     Zone(),
		Version:  s.version,
	}
	if s.Release != nil {
		info.Update, info.Required = s.Release()
	}
	return info
}

// Zone is the server's time zone, reread every time, so changing the time zone needs no restart.
func Zone() string {
	p, _ := os.Readlink("/etc/localtime")
	_, name, _ := strings.Cut(p, "zoneinfo/")
	return name
}

// lookup returns the rest of the first line in the file that starts with prefix.
func lookup(path, prefix string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if rest, ok := strings.CutPrefix(sc.Text(), prefix); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// primaryIP returns the local address used by the default route. UDP Dial only looks up the routing table and sends no data.
func primaryIP() string {
	conn, err := net.Dial("udp", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}
