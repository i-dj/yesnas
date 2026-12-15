package metrics

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	sectorSize   = 512 // /proc/diskstats always uses 512-byte units
	rescanEvery  = 60  // re-identify network interfaces and drives every this many samples (hot plug)
	bitsPerMbit  = 1e6
	bytesPerMB   = 1e6
	kibPerGiB    = 1 << 20
	milliCelsius = 1000
)

// counters are the kernel's cumulative counts; subtracting two gives a rate.
type counters struct {
	busy, total      uint64 // CPU time slices
	rx, tx           uint64 // bytes
	sectRead, sectWr uint64
	slept            uint64 // ms the graphics processor spent asleep
	gpu              bool   // slept was read
}

// Reader reads /proc and /sys directly. Files stay open and buffers are reused, so once running steadily each sample allocates almost no memory.
type Reader struct {
	root                       string
	stat, mem, net, disk, temp *procFile
	rc6                        *procFile // milliseconds the graphics processor has slept

	nics, disks map[string]struct{} // count only physical devices, to avoid double counting with bridges and LVM
	prev        counters
	perDisk     map[string]uint64 // sectors read and written last time on each drive
	prevAt      time.Time
	reads       int

	down, up float32 // the last network speed
	held     bool    // the last network speed was reused
}

func NewReader(root string) *Reader {
	proc := func(name string) *procFile { return &procFile{path: filepath.Join(root, "proc", name)} }
	return &Reader{
		root: root,
		stat: proc("stat"), mem: proc("meminfo"), net: proc("net/dev"), disk: proc("diskstats"),
		temp: &procFile{path: cpuTempPath(root)},
		rc6:  &procFile{path: gpuSleepPath(root)},
	}
}

// Read takes one sample. The first time (or right after devices change) there is no baseline to compare, and ok is false.
func (r *Reader) Read(now time.Time) (s Sample, ok bool) {
	rebased := false
	if r.reads%rescanEvery == 0 {
		rebased = r.rescan()
	}
	r.reads++

	var cur counters
	cur.busy, cur.total = parseCPU(r.stat.read())
	cur.rx, cur.tx = parseNet(r.net.read(), r.nics)
	diskNow := map[string]uint64{}
	cur.sectRead, cur.sectWr = parseDisk(r.disk.read(), r.disks, diskNow)
	if b := bytes.TrimSpace(r.rc6.read()); len(b) > 0 {
		cur.slept, cur.gpu = parseUint(b), true
	}
	diskPrev := r.perDisk
	r.perDisk = diskNow

	prev, secs := r.prev, now.Sub(r.prevAt).Seconds()
	r.prev, r.prevAt = cur, now
	if rebased || secs <= 0 {
		r.down, r.up, r.held = 0, 0, false
		return Sample{}, false
	}
	rate := func(cur, prev uint64) float64 { return float64(delta(cur, prev)) / secs }

	s = Sample{
		T:     now.UnixMilli(),
		Mem:   round(float64(parseMemUsed(r.mem.read()))/kibPerGiB, 2),
		Down:  round(rate(cur.rx, prev.rx)*8/bitsPerMbit, 2),
		Up:    round(rate(cur.tx, prev.tx)*8/bitsPerMbit, 2),
		Read:  round(rate(cur.sectRead, prev.sectRead)*sectorSize/bytesPerMB, 2),
		Write: round(rate(cur.sectWr, prev.sectWr)*sectorSize/bytesPerMB, 2),
		Temp:  round(float64(parseUint(bytes.TrimSpace(r.temp.read())))/milliCelsius, 0),
	}
	// the time it was not asleep is the time it was busy; a counter that went backwards has started over
	if cur.gpu && prev.gpu && cur.slept >= prev.slept {
		busy := round(max(0, min(100, 100*(1-float64(cur.slept-prev.slept)/(secs*1000)))), 1)
		s.GPU = &busy
	}
	// Some network interfaces update their counters only every 1.024 seconds, so every 40-odd seconds one sample sees no change though traffic never stopped.
	// When there is no change the first time, reuse the last speed; only two unchanged samples in a row mean there is really no traffic.
	for name, n := range diskNow {
		if old, seen := diskPrev[name]; seen {
			if v := round(rate(n, old)*sectorSize/bytesPerMB, 2); v > 0 {
				if s.IO == nil {
					s.IO = map[string]float32{}
				}
				s.IO[name] = v
			}
		}
	}
	if cur.rx == prev.rx && cur.tx == prev.tx && !r.held {
		s.Down, s.Up, r.held = r.down, r.up, true
	} else {
		r.held = cur.rx == prev.rx && cur.tx == prev.tx
	}
	r.down, r.up = s.Down, s.Up
	if total := delta(cur.total, prev.total); total > 0 {
		s.CPU = round(100*float64(delta(cur.busy, prev.busy))/float64(total), 1)
	}
	return s, true
}

// rescan re-identifies physical devices and returns whether anything changed.
func (r *Reader) rescan() bool {
	nics, disks := physical(r.root, "sys/class/net"), physical(r.root, "sys/block")
	same := r.nics != nil && sameKeys(nics, r.nics) && sameKeys(disks, r.disks)
	r.nics, r.disks = nics, disks
	return !same
}

// physical lists devices with real hardware: virtual devices have no device link.
func physical(root, dir string) map[string]struct{} {
	out := map[string]struct{}{}
	entries, _ := os.ReadDir(filepath.Join(root, dir))
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(root, dir, e.Name(), "device")); err == nil {
			out[e.Name()] = struct{}{}
		}
	}
	return out
}

func sameKeys(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

// cpuTempPath finds the sensor for the CPU package temperature.
func cpuTempPath(root string) string {
	dirs, _ := filepath.Glob(filepath.Join(root, "sys/class/hwmon/hwmon*"))
	for _, d := range dirs {
		name, _ := os.ReadFile(filepath.Join(d, "name"))
		if slices.Contains([]string{"coretemp", "k10temp", "zenpower", "cpu_thermal"}, strings.TrimSpace(string(name))) {
			return filepath.Join(d, "temp1_input")
		}
	}
	return ""
}

// gpuSleepPath finds the sleep counter of an Intel graphics processor, which anyone may read, unlike its usage counters.
// Empty when there is none, or when sleeping is turned off and the counter would never move.
func gpuSleepPath(root string) string {
	paths, _ := filepath.Glob(filepath.Join(root, "sys/class/drm/card*/gt/gt0/rc6_residency_ms"))
	for _, p := range paths {
		if on, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "rc6_enable")); strings.TrimSpace(string(on)) != "0" {
			return p
		}
	}
	return ""
}

/* —— parsing —— */

// parseCPU takes the first line: user nice system idle iowait irq softirq steal.
func parseCPU(b []byte) (busy, total uint64) {
	line, _, _ := bytes.Cut(b, []byte{'\n'})
	f := fields(line)
	f.next()
	for i := range 8 {
		v := parseUint(f.next())
		total += v
		if i != 3 && i != 4 {
			busy += v
		}
	}
	return busy, total
}

// parseMemUsed returns used memory (KiB); cache is not counted as used.
func parseMemUsed(b []byte) uint64 {
	var total, avail uint64
	for len(b) > 0 && (total == 0 || avail == 0) {
		var line []byte
		line, b, _ = bytes.Cut(b, []byte{'\n'})
		f := fields(line)
		switch string(f.next()) {
		case "MemTotal:":
			total = parseUint(f.next())
		case "MemAvailable:":
			avail = parseUint(f.next())
		}
	}
	return delta(total, avail)
}

func parseNet(b []byte, nics map[string]struct{}) (rx, tx uint64) {
	for len(b) > 0 {
		var line []byte
		line, b, _ = bytes.Cut(b, []byte{'\n'})
		name, rest, ok := bytes.Cut(line, []byte{':'})
		if _, want := nics[string(bytes.TrimSpace(name))]; !ok || !want {
			continue
		}
		f := fields(rest)
		rx += parseUint(f.next())
		f.skip(7)
		tx += parseUint(f.next())
	}
	return rx, tx
}

// parseDisk counts the sectors read and written across all physical drives; when each is not nil, it also records each drive's read/write total.
func parseDisk(b []byte, disks map[string]struct{}, each map[string]uint64) (read, written uint64) {
	for len(b) > 0 {
		var line []byte
		line, b, _ = bytes.Cut(b, []byte{'\n'})
		f := fields(line)
		f.skip(2) // major and minor device numbers
		name := f.next()
		if _, want := disks[string(name)]; !want {
			continue
		}
		f.skip(2)
		rd := parseUint(f.next())
		f.skip(3)
		wr := parseUint(f.next())
		read += rd
		written += wr
		if each != nil {
			each[string(name)] = rd + wr
		}
	}
	return read, written
}

// fields takes out the whitespace-separated fields one by one, allocating no memory.
type fields []byte

func (f *fields) next() []byte {
	b := bytes.TrimLeft(*f, " \t")
	end := bytes.IndexAny(b, " \t")
	if end < 0 {
		end = len(b)
	}
	*f = fields(b[end:])
	return b[:end]
}

func (f *fields) skip(n int) {
	for range n {
		f.next()
	}
}

func parseUint(b []byte) (n uint64) {
	for _, c := range b {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + uint64(c-'0')
	}
	return n
}

// delta prevents underflow when a counter resets to zero.
func delta(cur, prev uint64) uint64 {
	if cur < prev {
		return 0
	}
	return cur - prev
}

// procFile reads the same kernel file repeatedly; reading from the start gives the latest content.
type procFile struct {
	path string
	f    *os.File
	buf  []byte
}

// The content returned by read is valid until the next read; empty if it cannot be read.
func (p *procFile) read() []byte {
	if p.path == "" {
		return nil
	}
	if p.f == nil {
		f, err := os.Open(p.path)
		if err != nil {
			return nil
		}
		p.f, p.buf = f, make([]byte, 8<<10)
	}
	n := 0
	for {
		if n == len(p.buf) {
			p.buf = append(p.buf, make([]byte, len(p.buf))...)
		}
		m, err := p.f.ReadAt(p.buf[n:], int64(n))
		n += m
		if err == io.EOF {
			return p.buf[:n]
		}
		if err != nil {
			p.f.Close()
			p.f = nil // the device may have been reloaded; reopen next time
			return nil
		}
	}
}
