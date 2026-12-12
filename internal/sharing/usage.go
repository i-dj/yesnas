package sharing

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"yesnas/internal/httpx"
	"yesnas/internal/shares"
)

const (
	trafficKey = "sharing.traffic"
	watched    = 2 * time.Second  // when someone is watching
	unwatched  = 30 * time.Second // when nobody is watching, only to accumulate traffic
	davOnline  = 2 * time.Minute  // WebDAV has no connections; a recent request counts as online
	nfsPort    = 2049
)

type person struct {
	Name  string   `json:"name"` // NFS has no accounts, empty
	IP    []string `json:"ip"`
	Proto []string `json:"proto"`
}

// In shareUsage, Up is upload to the NAS and Down is download from the NAS.
type shareUsage struct {
	People  []person `json:"people"`
	Up      uint64   `json:"up"` // per second
	Down    uint64   `json:"down"`
	UpDay   uint64   `json:"upDay"` // last 24 hours
	DownDay uint64   `json:"downDay"`
}

type counter struct {
	share    string
	up, down uint64
}

type hour struct {
	H    int64  `json:"h"` // hours since 1970
	Up   uint64 `json:"up"`
	Down uint64 `json:"down"`
}

type davUser struct {
	share, name, ip string
}

type davSeen struct {
	last   time.Time
	active int
}

type meter struct {
	sync.Mutex
	asked   time.Time // last time someone watched
	at      time.Time
	last    map[string]map[string]counter // protocol → connection → previous counter
	hours   map[string][]hour             // share → last 24 hours
	dirty   bool
	dav     map[string]counter
	davSeen map[davUser]*davSeen
	now     map[string]*shareUsage
	smb     bool // SMB can be queried
	retry   time.Time
	wake    chan struct{}
}

func newMeter() *meter {
	return &meter{last: map[string]map[string]counter{}, hours: map[string][]hour{}, dav: map[string]counter{}, davSeen: map[davUser]*davSeen{}, now: map[string]*shareUsage{}, wake: make(chan struct{}, 1)}
}

func manualID(name string) string { return "manual-" + name }

// add records the current counters of one protocol and returns how much each share grew since last time. The first time it is only a starting point.
func (m *meter) add(proto string, now map[string]counter) map[string]counter {
	out := map[string]counter{}
	old, started := m.last[proto]
	m.last[proto] = now
	if !started {
		return out
	}
	for k, c := range now {
		p := old[k]
		if c.up < p.up || c.down < p.down { // counting restarted
			p = counter{}
		}
		t := out[c.share]
		out[c.share] = counter{up: t.up + c.up - p.up, down: t.down + c.down - p.down}
	}
	return out
}

// spend adds the new traffic to this hour.
func (m *meter) spend(id string, c counter, now time.Time) {
	if c.up+c.down == 0 {
		return
	}
	h, list := now.Unix()/3600, m.hours[id]
	if n := len(list); n == 0 || list[n-1].H != h {
		list = append(list, hour{H: h})
	}
	list[len(list)-1].Up += c.up
	list[len(list)-1].Down += c.down
	m.hours[id] = list
	m.dirty = true
}

func (u *shareUsage) join(name, ip, proto string) {
	i := slices.IndexFunc(u.People, func(p person) bool {
		return strings.EqualFold(p.Name, name) && (name != "" || slices.Contains(p.IP, ip))
	})
	if i < 0 {
		u.People = append(u.People, person{Name: name})
		i = len(u.People) - 1
	}
	p := &u.People[i]
	if !slices.Contains(p.IP, ip) {
		p.IP = append(p.IP, ip)
		slices.Sort(p.IP)
	}
	if !slices.Contains(p.Proto, proto) {
		p.Proto = append(p.Proto, proto)
		slices.Sort(p.Proto)
	}
}

// sample queries all protocols once.
func (s *Service) sample(ctx context.Context) {
	m, d := s.meter, s.snapshot()
	ids, next := map[string]string{}, map[string]*shareUsage{}
	for _, x := range d.Shares {
		ids[strings.ToLower(x.Name)] = x.ID
		next[x.ID] = &shareUsage{People: []person{}}
	}
	of := func(name string) (string, *shareUsage) {
		id := ids[strings.ToLower(name)]
		if id == "" {
			id = manualID(name)
		}
		if next[id] == nil {
			next[id] = &shareUsage{People: []person{}}
		}
		return id, next[id]
	}

	var smb *shares.Usage
	if time.Now().After(m.retry) {
		st, err := helper(ctx, "usage", shares.Request{})
		if err == nil && st.Usage == nil {
			err = errors.New("no usage")
		}
		if err != nil { // the component is too old or SMB is not running; ask again later
			m.retry = time.Now().Add(time.Minute)
			slog.Debug("smb usage", "err", err)
		}
		smb = st.Usage
	}
	nfs, clients := nfsStats(), nfsClients()

	now := time.Now()
	m.Lock()
	defer m.Unlock()
	fresh := []map[string]counter{}
	if smb != nil {
		c := map[string]counter{}
		for _, t := range smb.Traffic {
			id, _ := of(t.Share)
			c[t.Key] = counter{id, t.Up, t.Down}
		}
		fresh = append(fresh, m.add("SMB", c))
		for _, x := range smb.Conns {
			_, u := of(x.Share)
			u.join(x.User, x.IP, "SMB")
		}
	}
	c := map[string]counter{}
	for _, x := range d.Shares {
		p := s.path(x)
		if p == "" || !slices.Contains(x.Proto, "NFS") {
			continue
		}
		used := false
		for _, e := range nfs {
			if e.path == p {
				used = true
				c[e.path+"\t"+e.client] = counter{x.ID, e.write, e.read}
			}
		}
		// the system only says who is connected to NFS, not which share: it counts only if someone used it and the address is allowed
		for _, ip := range clients {
			if used && allowed(x.Hosts, ip) {
				next[x.ID].join("", ip.String(), "NFS")
			}
		}
	}
	fresh = append(fresh, m.add("NFS", c))
	c = map[string]counter{}
	for id, x := range m.dav {
		c[id] = counter{id, x.up, x.down}
	}
	fresh = append(fresh, m.add(webDAV, c))
	for k, x := range m.davSeen {
		if x.active == 0 && now.Sub(x.last) > davOnline {
			delete(m.davSeen, k)
		} else if u := next[k.share]; u != nil {
			u.join(k.name, k.ip, webDAV)
		}
	}

	secs := now.Sub(m.at).Seconds()
	for id, u := range next {
		sum := counter{}
		for _, f := range fresh {
			sum.up += f[id].up
			sum.down += f[id].down
		}
		if !m.at.IsZero() && secs > 0 {
			u.Up, u.Down = uint64(float64(sum.up)/secs), uint64(float64(sum.down)/secs)
		}
		m.spend(id, sum, now)
		slices.SortFunc(u.People, func(a, b person) int { return strings.Compare(a.Name+a.IP[0], b.Name+b.IP[0]) })
	}
	for id, list := range m.hours {
		list = slices.DeleteFunc(list, func(h hour) bool { return h.H <= now.Unix()/3600-24 })
		if m.hours[id] = list; len(list) == 0 {
			delete(m.hours, id)
		}
		if u := next[id]; u != nil {
			for _, h := range list {
				u.UpDay += h.Up
				u.DownDay += h.Down
			}
		}
	}
	m.at, m.now, m.smb = now, next, smb != nil
}

// meterRun counts continuously and saves the traffic every 5 minutes.
func (s *Service) meterRun(ctx context.Context) {
	m := s.meter
	save := func() {
		m.Lock()
		list, dirty := map[string][]hour{}, m.dirty
		for id, h := range m.hours {
			list[id] = slices.Clone(h)
		}
		m.dirty = false
		m.Unlock()
		if !dirty {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.store.Save(ctx, trafficKey, list); err != nil {
			slog.Warn("share traffic", "err", err)
		}
	}
	defer save()
	saved := time.Now()
	for {
		one, cancel := context.WithTimeout(ctx, 10*time.Second)
		s.sample(one)
		cancel()
		if time.Since(saved) > 5*time.Minute {
			saved = time.Now()
			save()
		}
		m.Lock()
		wait := unwatched
		if time.Since(m.asked) < 10*time.Second {
			wait = watched
		}
		m.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-time.After(wait):
		}
	}
}

func (s *Service) usage(w http.ResponseWriter, _ *http.Request) {
	m := s.meter
	m.Lock()
	defer m.Unlock()
	if time.Since(m.asked) > 10*time.Second { // just started watching; query once right away
		select {
		case m.wake <- struct{}{}:
		default:
		}
	}
	m.asked = time.Now()
	httpx.JSON(w, map[string]any{"smb": m.smb, "shares": m.now})
}

/* —— WebDAV —— */

// track records who is using which share and counts this request's traffic; call the returned function when done.
func (m *meter) track(w http.ResponseWriter, r *http.Request, id, name, ip string) (http.ResponseWriter, func()) {
	k := davUser{id, strings.ToLower(name), ip}
	m.Lock()
	defer m.Unlock()
	seen := m.davSeen[k]
	if seen == nil {
		seen = &davSeen{}
		m.davSeen[k] = seen
	}
	seen.active++
	add := func(up, down int) {
		m.Lock()
		defer m.Unlock()
		c := m.dav[id]
		m.dav[id] = counter{up: c.up + uint64(up), down: c.down + uint64(down)}
	}
	switch r.Method {
	case "PUT":
		r.Body = &countBody{r.Body, func(n int) { add(n, 0) }}
	case "GET":
		w = &countWriter{w, func(n int) { add(0, n) }}
	}
	return w, func() {
		m.Lock()
		defer m.Unlock()
		seen.active--
		seen.last = time.Now()
	}
}

type countBody struct {
	io.ReadCloser
	add func(int)
}

func (b *countBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.add(n)
	return n, err
}

type countWriter struct {
	http.ResponseWriter
	add func(int)
}

func (w *countWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *countWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.add(n)
	return n, err
}

/* —— NFS —— */

type export struct {
	path, client string
	read, write  uint64
}

func nfsStats() []export {
	b, _ := os.ReadFile("/proc/fs/nfsd/export_stats") // absent when NFS is off
	return parseExports(string(b))
}

var octal = regexp.MustCompile(`\\[0-7]{3}`)

// parseExports: one line per share, "path client start-time", with the indented lines below being counters.
func parseExports(text string) (out []export) {
	plain := func(s string) string {
		return octal.ReplaceAllStringFunc(s, func(x string) string {
			n, _ := strconv.ParseUint(x[1:], 8, 8)
			return string([]byte{byte(n)})
		})
	}
	for l := range strings.Lines(text) {
		f := strings.Fields(l)
		switch {
		case len(f) < 2 || l[0] == '#':
		case l[0] != '\t' && l[0] != ' ':
			out = append(out, export{path: plain(f[0]), client: f[1]})
		case len(out) > 0:
			n, _ := strconv.ParseUint(f[1], 10, 64)
			switch f[0] {
			case "io_read:":
				out[len(out)-1].read = n
			case "io_write:":
				out[len(out)-1].write = n
			}
		}
	}
	return out
}

func nfsClients() (out []netip.Addr) {
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		for sc := bufio.NewScanner(f); sc.Scan(); {
			if ip, ok := peer(sc.Text(), nfsPort); ok && !slices.Contains(out, ip) {
				out = append(out, ip)
			}
		}
		f.Close()
	}
	return out
}

// peer takes the peer address connected to this machine's port from one line of /proc/net/tcp.
func peer(line string, port int64) (ip netip.Addr, ok bool) {
	f := strings.Fields(line)
	if len(f) < 4 || f[3] != "01" { // an established connection
		return ip, false
	}
	_, local, _ := strings.Cut(f[1], ":")
	if n, err := strconv.ParseInt(local, 16, 32); err != nil || n != port {
		return ip, false
	}
	host, _, _ := strings.Cut(f[2], ":")
	b, err := hex.DecodeString(host)
	if err != nil {
		return ip, false
	}
	for i := 0; i+4 <= len(b); i += 4 { // every 4 bytes are reversed
		slices.Reverse(b[i : i+4])
	}
	ip, ok = netip.AddrFromSlice(b)
	return ip.Unmap(), ok
}

func allowed(hosts []string, ip netip.Addr) bool {
	return slices.ContainsFunc(hosts, func(h string) bool {
		if p, err := netip.ParsePrefix(h); err == nil {
			return p.Contains(ip)
		}
		a, err := netip.ParseAddr(h)
		return err == nil && a == ip
	})
}
