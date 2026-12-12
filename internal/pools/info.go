package pools

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"yesnas/internal/storage"
)

// Info reads health, speed tests and check results.
func (m *Manager) Info(ctx context.Context) (storage.Info, error) {
	out := storage.Info{Disks: map[string]*storage.Smart{}, Pools: map[string]*storage.PoolInfo{}, Old: map[string]*storage.Old{}}
	tree, err := storage.ReadBlocks(ctx)
	if err != nil {
		return out, err
	}
	st := m.state(nil)
	for _, d := range tree {
		if s := m.smart(ctx, d); s != nil {
			v := *s
			v.LastTest = st.Tests[d.Serial]
			out.Disks[d.Kname] = &v
		}
		if o, err := old(tree, d, func() ([]pv, error) { return readPVs(ctx) }); err == nil {
			out.Old[d.Kname] = o
		}
	}
	var walk func(b block)
	walk = func(b block) {
		for _, c := range b.Children {
			walk(c)
		}
		if b.UUID == "" || out.Pools[b.UUID] != nil {
			return
		}
		t, err := find(tree, b.UUID)
		if err != nil {
			return
		}
		p := &storage.PoolInfo{Read: st.Bench[b.UUID][0], Write: st.Bench[b.UUID][1]}
		if t.fs == "btrfs" && len(t.mounts) > 0 {
			text, _ := exec.CommandContext(ctx, "btrfs", "scrub", "status", t.mounts[0]).Output()
			readScrub(string(text), p)
		} else {
			s := st.Scrubs[b.UUID]
			p.Scrub, p.ScrubOK, p.Scrubbing = s.T, s.OK, st.Checking[b.UUID]
			if a, ok := storage.ReadArray(t.md); ok {
				p.Pct = a.Pct
			}
		}
		out.Pools[b.UUID] = p
	}
	for _, d := range tree {
		walk(d)
	}
	return out, nil
}

var percent = regexp.MustCompile(`\(([\d.]+)%\)`)

// readScrub parses the output of btrfs scrub status.
func readScrub(text string, p *storage.PoolInfo) {
	for l := range strings.Lines(text) {
		k, v, _ := strings.Cut(l, ":")
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Scrub started", "Scrub resumed":
			if t, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", v, time.Local); err == nil {
				p.Scrub = t.UnixMilli()
			}
		case "Status":
			p.Scrubbing = v == "running"
		case "Error summary":
			p.ScrubOK = v == "no errors found"
		case "Bytes scrubbed":
			if x := percent.FindStringSubmatch(v); x != nil {
				p.Pct, _ = strconv.ParseFloat(x[1], 64)
			}
		}
	}
}

type reading struct {
	at    time.Time
	smart *storage.Smart
}

// smart reads drive health, once every 5 minutes, and every time during a test.
func (m *Manager) smart(ctx context.Context, d block) *storage.Smart {
	m.reading.Lock()
	defer m.reading.Unlock()
	key := d.Kname + d.Serial
	last := m.smarts[key]
	if time.Since(last.at) < 5*time.Minute && (last.smart == nil || last.smart.Testing == nil) {
		return last.smart
	}
	// do not wake a sleeping spinning drive; reuse the last result
	args := []string{"--json", "--all", "--nocheck=standby"}
	if d.Tran == "nvme" {
		args = []string{"--json", "--all", "--log=selftest"}
	}
	out, _ := exec.CommandContext(ctx, "smartctl", append(args, "/dev/"+d.Kname)...).Output() // the exit code carries various warnings and does not mean failure
	if s := parseSmart(out); s != nil {
		last.smart = s
	}
	last.at = time.Now()
	if m.smarts == nil {
		m.smarts = map[string]reading{}
	}
	m.smarts[key] = last
	return last.smart
}

func parseSmart(b []byte) *storage.Smart {
	var j struct {
		Firmware string                 `json:"firmware_version"`
		Status   *struct{ Passed bool } `json:"smart_status"`
		OnTime   struct{ Hours int }    `json:"power_on_time"`
		Cycles   int                    `json:"power_cycle_count"`
		Speed    struct {
			Current struct{ String string } `json:"current"`
		} `json:"interface_speed"`
		NVMe *struct {
			Critical  int    `json:"critical_warning"`
			Temp      int    `json:"temperature"`
			Spare     int    `json:"available_spare"`
			SpareMin  int    `json:"available_spare_threshold"`
			Used      int    `json:"percentage_used"`
			Written   uint64 `json:"data_units_written"`
			Read      uint64 `json:"data_units_read"`
			Hours     int    `json:"power_on_hours"`
			Cycles    int    `json:"power_cycles"`
			Unsafe    int    `json:"unsafe_shutdowns"`
			MediaErrs int    `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
		NVMeTest struct {
			Op    struct{ Value int } `json:"current_self_test_operation"`
			Pct   int                 `json:"current_self_test_completion_percent"`
			Table []struct {
				Code   struct{ Value int } `json:"self_test_code"`
				Result struct{ Value int } `json:"self_test_result"`
			}
		} `json:"nvme_self_test_log"`
		ATA struct {
			Table []struct {
				ID            int
				Name          string
				Value, Thresh int
				Raw           struct {
					Value  int
					String string
				}
			}
		} `json:"ata_smart_attributes"`
		ATALog struct {
			Standard struct {
				Table []struct{ Type, Status struct{ Value int } }
			}
		} `json:"ata_smart_self_test_log"`
		ATATest struct {
			Self struct {
				Status struct {
					Value     int
					Remaining int `json:"remaining_percent"`
				}
			} `json:"self_test"`
		} `json:"ata_smart_data"`
	}
	if json.Unmarshal(b, &j) != nil || j.Status == nil {
		return nil
	}
	s := &storage.Smart{Score: 100, Hours: j.OnTime.Hours, Cycles: j.Cycles, Firmware: j.Firmware, Iface: j.Speed.Current.String, Attrs: []storage.Attr{}}
	if j.Speed.Current.String != "" {
		s.Iface = "SATA " + j.Speed.Current.String
	}
	bad := func(score int, why string) {
		s.Score, s.Warn = min(s.Score, score), cmp.Or(s.Warn, why)
	}
	if !j.Status.Passed {
		s.Failed = true
		bad(10, "The drive failed its self-test. Back it up and replace it soon.")
	}
	// the newest entry in the test log is first
	if t := j.NVMeTest.Table; len(t) > 0 {
		s.Full, s.Result = t[0].Code.Value == 2, verdict(t[0].Result.Value, 5, 7)
	} else if t := j.ATALog.Standard.Table; len(t) > 0 {
		s.Full, s.Result = t[0].Type.Value&0x7f == 2, verdict(t[0].Status.Value>>4, 3, 8)
	}
	if s.Result == "failed" {
		bad(20, "The last test found a fault. Back up and replace the drive soon.")
	}
	if n := j.NVMe; n != nil {
		s.Hours, s.Cycles, s.Life, s.Written = n.Hours, n.Cycles, max(0, 100-n.Used), n.Written*512000
		s.Score = min(s.Score, s.Life)
		if n.Critical != 0 {
			bad(40, "The drive reported a critical warning. Back it up soon.")
		}
		if n.MediaErrs > 0 {
			bad(60, "Read or write errors have occurred. Keep an eye on it and back up your data.")
		}
		if n.Used >= 90 {
			bad(10, "Almost worn out. Get ready to replace it.")
		}
		if n.Spare < n.SpareMin {
			bad(30, "Spare space is low. Get ready to replace it.")
		}
		add := func(name string, raw string, warn bool) {
			s.Attrs = append(s.Attrs, storage.Attr{Name: name, Cur: -1, Min: -1, Raw: raw, Warn: warn})
		}
		add("Critical Warning", strconv.Itoa(n.Critical), n.Critical != 0)
		s.Attrs = append(s.Attrs, storage.Attr{Name: "Available Spare", Cur: n.Spare, Min: n.SpareMin, Raw: fmt.Sprintf("%d%%", n.Spare), Warn: n.Spare < n.SpareMin})
		add("Percentage Used", fmt.Sprintf("%d%%", n.Used), n.Used >= 90)
		add("Temperature", fmt.Sprintf("%d°C", n.Temp), false)
		add("Data Written", tb(n.Written), false)
		add("Data Read", tb(n.Read), false)
		add("Power On Hours", strconv.Itoa(n.Hours), false)
		add("Power Cycles", strconv.Itoa(n.Cycles), false)
		add("Unsafe Shutdowns", strconv.Itoa(n.Unsafe), false)
		add("Media Errors", strconv.Itoa(n.MediaErrs), n.MediaErrs > 0)
		if j.NVMeTest.Op.Value != 0 {
			s.Testing = &j.NVMeTest.Pct
		}
		return s
	}
	for _, a := range j.ATA.Table {
		warn := a.Thresh > 0 && a.Value <= a.Thresh
		switch a.ID {
		case 5:
			s.Realloc = a.Raw.Value
			if warn = warn || a.Raw.Value > 0; warn {
				bad(85, "Bad sectors are being reallocated. Keep an eye on it and back up your data.")
			}
		case 197, 198:
			if warn = warn || a.Raw.Value > 0; warn {
				bad(60, "Some sectors can't be read. Back up soon.")
			}
		}
		s.Attrs = append(s.Attrs, storage.Attr{ID: a.ID, Name: strings.ReplaceAll(a.Name, "_", " "), Cur: a.Value, Min: a.Thresh, Raw: a.Raw.String, Warn: warn})
	}
	if st := j.ATATest.Self.Status; st.Value>>4 == 15 {
		done := 100 - st.Remaining
		s.Testing = &done
	}
	return s
}

// verdict translates the test result code: 0 is passed, from to to means a fault was found, and others mean it stopped midway.
func verdict(code, from, to int) string {
	switch {
	case code == 0:
		return "ok"
	case code >= from && code <= to:
		return "failed"
	}
	return "stopped"
}

func tb(units uint64) string { return fmt.Sprintf("%.1f TB", float64(units)*512000/1e12) }

// test makes the drive run a self-test; data is not affected.
func (m *Manager) test(ctx context.Context, tree []block, name string, full bool) error {
	for _, d := range tree {
		if d.Kname != name {
			continue
		}
		kind := "short"
		if full {
			kind = "long"
		}
		if out, err := exec.CommandContext(ctx, "smartctl", "--test="+kind, "/dev/"+name).CombinedOutput(); err != nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			return fmt.Errorf("The drive didn't start the test. It may not support self-tests: %s", lines[len(lines)-1])
		}
		m.state(func(s *state) { s.Tests[d.Serial] = time.Now().UnixMilli() })
		m.reading.Lock()
		delete(m.smarts, d.Kname+d.Serial)
		m.reading.Unlock()
		return nil
	}
	return errors.New("Drive not found")
}

// bench writes and then reads a 4 GB temporary file, bypassing the cache, and measures the drive itself.
func (m *Manager) bench(ctx context.Context, t *target) (read, write float64, err error) {
	if len(t.mounts) == 0 {
		return 0, 0, errors.New("Mount it first")
	}
	const size = 4 << 30
	var fs syscall.Statfs_t
	if err := syscall.Statfs(t.mounts[0], &fs); err != nil || fs.Bavail*uint64(fs.Bsize) < size+2<<30 {
		return 0, 0, errors.New("Not enough free space. The speed test needs 6 GB.")
	}
	file := filepath.Join(t.mounts[0], ".yesnas-bench-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	defer func() {
		_ = os.Remove(file)
		_ = exec.CommandContext(ctx, "sync", "-f", t.mounts[0]).Run() // otherwise the used space takes a while to decrease
	}()
	if write, err = transfer(ctx, file, true, size); err != nil {
		return 0, 0, fmt.Errorf("Speed test couldn't write: %w", err)
	}
	// read with fio using asynchronous queued reads, like common speed test software; 4 threads reading synchronously cannot saturate a fast NVMe on Btrfs
	if read, err = fioRead(ctx, file); err != nil {
		read, err = transfer(ctx, file, false, size)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("Speed test couldn't read: %w", err)
	}
	m.state(func(s *state) { s.Bench[t.uuid] = [2]float64{read, write} })
	return read, write, nil
}

// transfer reads or writes size bytes sequentially, bypassing the cache, and returns MB/s. Four run at the same time, otherwise fast drives and arrays cannot be saturated.
func transfer(ctx context.Context, path string, write bool, size int64) (float64, error) {
	const block, workers = 8 << 20, 4
	flag := os.O_RDONLY
	if write {
		flag = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(path, flag|syscall.O_DIRECT, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if write {
		noCow(f)
		_ = syscall.Fallocate(int(f.Fd()), 0, 0, size) // some file systems do not support it; it is just a bit slower
	}
	// O_DIRECT requires memory to be page-aligned; fill with random data to avoid drive compression
	buf, err := syscall.Mmap(-1, 0, block*workers, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return 0, err
	}
	defer syscall.Munmap(buf)
	if write {
		_, _ = rand.Read(buf)
	}
	var next atomic.Int64
	done := make(chan error, workers)
	start := time.Now()
	for i := range workers {
		go func() {
			b := buf[i*block : (i+1)*block]
			for {
				at := next.Add(block) - block
				if at >= size {
					done <- nil
					return
				}
				err := ctx.Err()
				if err == nil && write {
					_, err = f.WriteAt(b, at)
				} else if err == nil {
					_, err = f.ReadAt(b, at)
				}
				if err != nil {
					done <- err
					return
				}
			}
		}()
	}
	for range workers { // memory can be released only after all finish
		err = cmp.Or(err, <-done)
	}
	if err == nil && write {
		err = f.Sync()
	}
	return float64(size) / 1e6 / time.Since(start).Seconds(), err
}

// fioRead uses fio, bypassing the cache and queuing 32 1 MB requests at once, to read the whole file sequentially, and returns MB/s; returns an error if fio is not installed.
func fioRead(ctx context.Context, file string) (float64, error) {
	bin, err := exec.LookPath("fio")
	if err != nil {
		return 0, err
	}
	out, err := exec.CommandContext(ctx, bin, "--name=read", "--filename="+file, "--rw=read", "--bs=1M", "--ioengine=libaio",
		"--direct=1", "--iodepth=32", "--readonly", "--output-format=json").Output()
	if err != nil {
		return 0, err
	}
	var r struct {
		Jobs []struct {
			Read struct {
				BwBytes float64 `json:"bw_bytes"`
			} `json:"read"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(out, &r); err != nil || len(r.Jobs) == 0 || r.Jobs[0].Read.BwBytes == 0 {
		return 0, errors.New("Couldn't understand the fio results")
	}
	return r.Jobs[0].Read.BwBytes / 1e6, nil
}
