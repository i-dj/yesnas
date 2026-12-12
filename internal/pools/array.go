package pools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/storage"
)

// array gets the array state; replacing a drive, hot spare and expansion all require redundancy.
func (t *target) array() (storage.Array, error) {
	a, ok := storage.ReadArray(t.md)
	if t.md == "" || !ok || a.Level != "raid1" && a.Level != "raid5" && a.Level != "raid6" {
		return a, errors.New("Only RAID 1, RAID 5, and RAID 6 support this")
	}
	if a.Action != "" {
		return a, errors.New("The array is syncing or scrubbing. Wait for it to finish.")
	}
	return a, nil
}

// join adds an empty drive to the array, first as a hot spare.
func (t *target) join(ctx context.Context, tree []block, a storage.Array, name string) (block, error) {
	ds, err := pick(tree, []string{name})
	if err != nil {
		return block{}, err
	}
	// leave room at the start of member drives for the array information
	if ds[0].Size < a.Need+(1<<20) {
		return block{}, errors.New("The new drive is too small")
	}
	if err := clean(ctx, ds[0]); err != nil {
		return block{}, err
	}
	return ds[0], run(ctx, "mdadm", "/dev/"+t.md, "--add", "/dev/"+name)
}

// leave removes an unused member drive from the array and wipes it.
func (t *target) leave(ctx context.Context, disk block) error {
	if err := run(ctx, "mdadm", "/dev/"+t.md, "--remove", "/dev/"+disk.Kname); err != nil {
		return err
	}
	return wipe(ctx, disk)
}

func (t *target) spare(a storage.Array) (block, bool) {
	for _, m := range t.members {
		if a.Members[m.node.Kname] == "spare" && m.node.Kname == m.disk.Kname {
			return m.disk, true
		}
	}
	return block{}, false
}

func (m *Manager) expand(ctx context.Context, tree []block, t *target, name string) error {
	a, err := t.array()
	if err != nil {
		return err
	}
	if a.Level == "raid1" || a.Degraded || len(t.mounts) == 0 {
		return errors.New("Only healthy RAID 5 and RAID 6 pools can be expanded with a drive")
	}
	if a.Disks >= 8 {
		return errors.New("Up to 8 drives")
	}
	d, err := t.join(ctx, tree, a, name)
	if err != nil {
		return err
	}
	// record it first, and tend expands the file system after sync completes
	m.state(func(s *state) { s.Grow[t.uuid] = true })
	if err := run(ctx, "mdadm", "--grow", "/dev/"+t.md, "--raid-devices="+strconv.Itoa(a.Disks+1)); err != nil {
		m.state(func(s *state) { delete(s.Grow, t.uuid) })
		_ = t.leave(ctx, d)
		return err
	}
	return nil
}

func (m *Manager) replace(ctx context.Context, tree []block, t *target, from, to string) error {
	a, err := t.array()
	if err != nil {
		return err
	}
	if !a.Degraded && a.Members[from] != "active" {
		return errors.New("The drive to replace isn't in this array")
	}
	d, err := t.join(ctx, tree, a, to)
	if err != nil {
		return err
	}
	if a.Degraded { // when a drive is already missing, adding one rebuilds automatically; there is no old drive to wipe
		m.state(func(s *state) { s.Replaced[t.uuid] = "" })
		return nil
	}
	// copy the data to the new drive first and then remove the old one, so there is always redundancy
	if err := run(ctx, "mdadm", "/dev/"+t.md, "--replace", "/dev/"+from, "--with", "/dev/"+to); err != nil {
		_ = t.leave(ctx, d)
		return err
	}
	for _, x := range t.members {
		if x.disk.Kname == from {
			m.state(func(s *state) { s.Replaced[t.uuid] = x.disk.Serial })
		}
	}
	return nil
}

func (m *Manager) setSpare(ctx context.Context, tree []block, t *target, name string) error {
	a, err := t.array()
	if err != nil {
		return err
	}
	old, had := t.spare(a)
	if name != "" {
		if _, err := t.join(ctx, tree, a, name); err != nil {
			return err
		}
	}
	if had {
		return t.leave(ctx, old)
	}
	return nil
}

// Tend finishes up periodically: after expansion it expands the file system; after a drive replacement it wipes the old drive, uses the extra space of the larger drive, and records the check result.
func (m *Manager) Tend(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		unthrottle()
		if s := m.state(nil); len(s.Grow)+len(s.Replaced)+len(s.Checking) == 0 || !m.mu.TryLock() {
			continue
		}
		// when the expansion or replacement command is stuck, it must not hold the lock forever, or all other storage operations get stuck too
		fctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		m.finish(fctx)
		cancel()
		m.mu.Unlock()
	}
}

// unthrottle lifts the upper limit on array sync speed (the system default is 200 MB/s, and 4 TB takes over 5 hours); the kernel still yields automatically when there is I/O.
func unthrottle() {
	files, _ := filepath.Glob("/sys/block/md*/md/sync_speed_max")
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && strings.Contains(string(b), "(system)") {
			_ = os.WriteFile(f, []byte("5000000"), 0o644)
		}
	}
}

func (m *Manager) finish(ctx context.Context) {
	tree, err := storage.ReadBlocks(ctx)
	if err != nil {
		return
	}
	s := m.state(nil)
	idle := func(id string) (*target, storage.Array, bool) {
		t, err := find(tree, id)
		if err != nil {
			return nil, storage.Array{}, false
		}
		a, ok := storage.ReadArray(t.md)
		return t, a, ok && a.Action == ""
	}
	for id := range s.Checking {
		if _, a, ok := idle(id); ok {
			m.state(func(s *state) {
				delete(s.Checking, id)
				// RAID 1 was not fully synced when built (--assume-clean); where nothing was written the two drives naturally differ,
				// and the kernel documentation also says a RAID 1 mismatch count may be nonzero in normal use, so it must not be taken as data corruption
				s.Scrubs[id] = scrub{time.Now().UnixMilli(), a.Mismatch == 0 || a.Level == "raid1"}
			})
		}
	}
	for id := range s.Grow {
		t, a, ok := idle(id)
		// after switching to a larger drive the space is available right away, without waiting for the new part to sync
		if t == nil || !ok && a.Action != "resync" || len(t.mounts) == 0 {
			continue
		}
		if err := t.grow(ctx); err != nil {
			slog.Error("grow", "pool", id, "err", err)
			continue
		}
		slog.Info("grown", "pool", id)
		m.state(func(s *state) { delete(s.Grow, id) })
	}
	for id, serial := range s.Replaced {
		t, a, ok := idle(id)
		if !ok || a.Degraded {
			continue
		}
		for _, x := range t.members {
			if serial != "" && x.disk.Serial == serial && x.disk.Kname == x.node.Kname && a.Members[x.disk.Kname] == "faulty" {
				err := t.leave(ctx, x.disk)
				slog.Info("replaced", "pool", id, "disk", x.disk.Kname, "err", err)
			}
		}
		m.state(func(s *state) { delete(s.Replaced, id) })
		if t.roomy(a) {
			err := m.enlarge(ctx, t)
			slog.Info("enlarge", "pool", id, "err", err)
		}
	}
}

// roomy means every member drive (including hot spares) is clearly larger than the part the array uses.
// Drives with the same nominal capacity differ slightly; do not resync for this bit of space.
func (t *target) roomy(a storage.Array) bool {
	for _, x := range t.members {
		if a.Members[x.node.Kname] != "faulty" && x.node.Size < a.Need+a.Need/10 {
			return false
		}
	}
	return a.Need > 0 && !a.Degraded
}

// enlarge makes the array use all the space of the member drives; the file system is expanded afterward by finish.
func (m *Manager) enlarge(ctx context.Context, t *target) error {
	m.state(func(s *state) { s.Grow[t.uuid] = true })
	err := run(ctx, "mdadm", "--grow", "/dev/"+t.md, "--size=max")
	if err != nil {
		m.state(func(s *state) { delete(s.Grow, t.uuid) })
	}
	return err
}

func (t *target) grow(ctx context.Context) error {
	dev := "/dev/" + t.dev
	if t.enc {
		if err := run(ctx, "cryptsetup", "resize", "--key-file", t.keyFile(), t.mapper()); err != nil {
			return err
		}
		dev = t.device()
	}
	switch t.fs {
	case "btrfs":
		return run(ctx, "btrfs", "filesystem", "resize", "max", t.mounts[0])
	case "ext4":
		return run(ctx, "resize2fs", dev)
	}
	return fmt.Errorf("Can't expand %s", t.fs)
}

func (m *Manager) scrub(ctx context.Context, t *target) error {
	if t.fs == "btrfs" && len(t.mounts) > 0 {
		// hand it to systemd, so updating this program does not interrupt it
		return run(ctx, "systemd-run", "--collect", "--quiet", "--unit=yesnas-scrub-"+t.uuid[:8], "btrfs", "scrub", "start", "-B", t.mounts[0])
	}
	if _, err := t.array(); err != nil {
		return errors.New("A single-drive ext4 pool doesn't support scrubbing, or the array is syncing")
	}
	// start first and record afterward: if it did not start, finish must not count it as "check passed"
	if err := os.WriteFile("/sys/block/"+t.md+"/md/sync_action", []byte("check"), 0o644); err != nil {
		return err
	}
	m.state(func(s *state) { s.Checking[t.uuid] = true })
	return nil
}
