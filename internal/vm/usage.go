package vm

// Usage over the last few minutes: CPU, memory, drive reads and writes, and network up and down, for display in charts.

import (
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/httpx"
)

const points = 60

// Speeds in Point are all bytes per second.
type Point struct {
	T     int64   `json:"t"`
	CPU   float64 `json:"cpu"`
	Mem   int64   `json:"mem"`
	Read  int64   `json:"read"`
	Write int64   `json:"write"`
	Down  int64   `json:"down"`
	Up    int64   `json:"up"`
}

// counts are total bytes since boot; net means there is a network card to count.
type counts struct {
	read, write, down, up int64
	net                   bool
}

type usage struct {
	last counts
	at   time.Time
	list []Point
}

// add records a point; right after an operation it looks several times in a row, and points too close together are not recorded.
func (u *usage) add(t time.Time, c counts, cpu float64, mem int64) {
	sec := t.Sub(u.at).Seconds()
	if !u.at.IsZero() && sec < 2 {
		return
	}
	if !u.at.IsZero() {
		per := func(now, was int64) int64 { return int64(float64(max(0, now-was)) / sec) }
		p := Point{T: t.UnixMilli(), CPU: cpu, Mem: mem, Read: per(c.read, u.last.read), Write: per(c.write, u.last.write)}
		if u.last.net {
			p.Down, p.Up = per(c.down, u.last.down), per(c.up, u.last.up)
		}
		u.list = append(u.list, p)
		u.list = u.list[max(0, len(u.list)-points):]
	}
	u.last, u.at = c, t
}

// blocks is the result of query-blockstats.
type blocks []struct {
	Qdev  string
	Stats struct {
		Read  int64 `json:"rd_bytes"`
		Write int64 `json:"wr_bytes"`
	}
}

// count adds the network card's traffic. The card on the network shared with the NAS is inside QEMU and has no statistics.
func (b blocks) count(v VM) (c counts) {
	for _, x := range b {
		c.read += x.Stats.Read
		c.write += x.Stats.Write
	}
	ids := []string{v.ID}
	for _, n := range v.Nics {
		ids = append(ids, n.ID)
	}
	for _, id := range ids {
		down, ok := netBytes(id, "rx_bytes")
		if !ok {
			continue
		}
		up, _ := netBytes(id, "tx_bytes")
		c.down, c.up, c.net = c.down+down, c.up+up, true
	}
	return c
}

func netBytes(id, what string) (int64, bool) {
	b, err := os.ReadFile("/sys/class/net/yv" + id + "/statistics/" + what)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}

func (s *Service) usage(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	out := struct {
		Net    bool    `json:"net"`
		Points []Point `json:"points"`
	}{Points: []Point{}}
	if n := s.live[r.PathValue("id")]; n != nil {
		out.Net, out.Points = n.usage.last.net, append(out.Points, slices.Clone(n.usage.list)...)
	}
	s.mu.Unlock()
	httpx.JSON(w, out)
}
