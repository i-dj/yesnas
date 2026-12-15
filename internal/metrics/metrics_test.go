package metrics

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	busy, total := parseCPU([]byte("cpu  10 1 5 80 4 0 2 0 0 0\ncpu0 1 1 1 1\n"))
	if busy != 18 || total != 102 {
		t.Errorf("cpu = %d/%d", busy, total)
	}
	if used := parseMemUsed([]byte("MemTotal:  1000 kB\nMemFree: 10 kB\nMemAvailable:  400 kB\n")); used != 600 {
		t.Errorf("mem = %d", used)
	}
	set := func(s string) map[string]struct{} { return map[string]struct{}{s: {}} }
	rx, tx := parseNet([]byte("head | x\n  eth0: 100 1 0 0 0 0 0 0 200 2 0\n    lo: 9 9 9 9 9 9 9 9 9\n"), set("eth0"))
	if rx != 100 || tx != 200 {
		t.Errorf("net = %d/%d", rx, tx)
	}
	each := map[string]uint64{}
	rd, wr := parseDisk([]byte(" 259 0 nvme0n1 5 0 70 1 6 0 90 1 0 0\n 252 0 dm-0 5 0 70 1 6 0 90 1\n"), set("nvme0n1"), each)
	if rd != 70 || wr != 90 || each["nvme0n1"] != 160 || len(each) != 1 {
		t.Errorf("disk = %d/%d", rd, wr)
	}
}

func TestReaderRates(t *testing.T) {
	root := t.TempDir()
	put := func(name, body string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("sys/class/net/eth0/device/x", "")
	put("sys/class/net/docker0/x", "")
	put("sys/block/sda/device/x", "")
	put("proc/stat", "cpu 0 0 0 100 0 0 0 0\n")
	put("proc/net/dev", "eth0: 0 0 0 0 0 0 0 0 0\ndocker0: 0 0 0 0 0 0 0 0 0\n")
	put("proc/diskstats", "8 0 sda 0 0 0 0 0 0 0\n")
	put("proc/meminfo", "MemTotal: 2097152 kB\nMemAvailable: 1048576 kB\n")

	r, now := NewReader(root), time.Unix(1000, 0)
	if _, ok := r.Read(now); ok {
		t.Fatal("first read has no baseline")
	}
	put("proc/stat", "cpu 25 0 0 175 0 0 0 0\n")
	put("proc/net/dev", "eth0: 2000000 0 0 0 0 0 0 0 500000\ndocker0: 9999999 0 0 0 0 0 0 0 0\n")
	put("proc/diskstats", "8 0 sda 0 0 4000 0 0 0 8000\n")
	s, ok := r.Read(now.Add(2 * time.Second))
	want := Sample{T: 1002000, CPU: 25, Mem: 1, Down: 8, Up: 2, Read: 1.02, Write: 2.05}
	if s.IO["sda"] != 3.07 || len(s.IO) != 1 {
		t.Errorf("io = %v", s.IO)
	}
	s.IO = nil
	if !ok || !reflect.DeepEqual(s, want) {
		t.Fatalf("got %+v, want %+v", s, want)
	}
	// the network interface counter is one beat late: reuse once, and if still unchanged it is 0, and stays 0 afterward
	for i, want := range []float32{2, 0, 0, 0} {
		if s, _ := r.Read(now.Add(time.Duration(3+i) * time.Second)); s.Up != want || s.Down != want*4 {
			t.Errorf("unchanged read %d: down %v up %v", i, s.Down, s.Up)
		}
	}
}

func TestHistoryRollsUp(t *testing.T) {
	h, start := NewHistory(), time.Unix(1_800_000_000, 0)
	minutes := 0
	for i := range 1201 { // 20 minutes and 1 second
		if _, ok := h.Add(Sample{T: start.Add(time.Duration(i) * time.Second).UnixMilli(), CPU: 10}); ok {
			minutes++
		}
	}
	now := start.Add(1200 * time.Second)
	if minutes != 20 {
		t.Errorf("minutes = %d", minutes)
	}
	for r, want := range map[Range]int{Live: 60, Hour: 21, Day: 2} {
		list, _ := h.List(r, now)
		if len(list) != want || list[0].CPU != 10 {
			t.Errorf("%s: %d points, want %d", r, len(list), want)
		}
		for i := 1; i < len(list); i++ {
			if list[i].T <= list[i-1].T {
				t.Fatalf("%s not ordered", r)
			}
		}
	}
	if list, _ := h.List(Live, now.Add(time.Hour)); len(list) != 0 {
		t.Error("stale points kept")
	}
}

func BenchmarkRead(b *testing.B) {
	r, now := NewReader("/"), time.Now()
	b.ReportAllocs()
	for i := range b.N {
		r.Read(now.Add(time.Duration(i) * time.Second))
	}
}

func TestReaderGPU(t *testing.T) {
	root := t.TempDir()
	put := func(body string) {
		p := filepath.Join(root, "sys/class/drm/card0/gt/gt0/rc6_residency_ms")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("1000\n")
	r, now := NewReader(root), time.Unix(1000, 0)
	r.Read(now)
	put("2500\n") // asleep for 1.5 of the 2 seconds
	if s, ok := r.Read(now.Add(2 * time.Second)); !ok || s.GPU == nil || *s.GPU != 25 {
		t.Errorf("gpu = %v", s.GPU)
	}
	put("10\n") // the counter started over
	if s, _ := r.Read(now.Add(3 * time.Second)); s.GPU != nil {
		t.Errorf("gpu after a restart = %v", *s.GPU)
	}
	if s, _ := NewReader(t.TempDir()).Read(now); s.GPU != nil {
		t.Error("gpu without a graphics processor")
	}
}
