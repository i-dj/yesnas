package storage

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"yesnas/internal/events"
)

// Drives: found as soon as they appear, and ones with data are mounted automatically; a USB drive plugged in while running is told once mounted.
// This covers drives inside the machine and plugged in alike; a pool the user unmounted stays unmounted (the root component remembers it).

// Removable is the source of external drive events in the log; the web page shows a prompt based on it.
const Removable = "External storage"

// LeftUnmounted is the root component's answer to an automatic mount of a pool the user unmounted.
const LeftUnmounted = "Left unmounted by the user"

// file systems that can be mounted directly, same as the root component
var mountable = []string{"ext4", "ext3", "xfs", "btrfs", "f2fs", "ntfs", "exfat", "vfat"}

type usbState struct {
	mu       sync.Mutex
	ready    bool                 // the first drive read is done; ones already plugged in before are not announced
	pools    map[string]bool      // storage pools seen last time
	blank    map[string]bool      // empty USB drives (number + serial number)
	mounting map[string]bool      // being mounted automatically
	tried    map[string]struct{}  // already automatically mounted since this plug-in (not mounted again after unmount)
	quiet    map[string]time.Time // drive → until when YesNAS itself is changing it (create, format, delete…); it is not announced as a new empty drive meanwhile
	present  map[string]plugged   // USB drives plugged in (number + serial number), to tell when one is pulled out
}

// plugged is what is known about a USB drive while it is in, to say what pulling it out means.
type plugged struct {
	id, name string
	system   bool // the USB stick YesNAS started from
	mounted  bool // a pool on it is mounted, so it wasn't ejected first
}

// unplugged tells a USB drive was pulled out. Drives are told apart by their number and serial number, not by pool,
// since formatting or creating a pool changes the pool's ID while the drive stays.
func unplugged(d plugged) (events.Level, string) {
	switch {
	case d.system:
		return events.Warn, fmt.Sprintf("%s, the USB stick YesNAS started from, was removed. Plug it back in before restarting.", d.name)
	case d.mounted:
		return events.Warn, fmt.Sprintf("%s was unplugged without ejecting. Files being written may be incomplete.", d.name)
	}
	return events.Info, fmt.Sprintf("%s was removed", d.name)
}

// detected is the notice for a USB drive plugged in: a heading, then the drive's name and capacity on a second line, which the web page shows under it.
func detected(name string, size uint64) string {
	return fmt.Sprintf("USB storage detected\n%s · %s", name, human(size))
}

// capacity adds up the sizes of the given drives.
func capacity(l *Layout, disks []string) uint64 {
	var n uint64
	for _, d := range l.Disks {
		if slices.Contains(disks, d.ID) {
			n += d.Size
		}
	}
	return n
}

// newlyIn tells whether a pool's drives include a USB drive that wasn't plugged in at the last read.
func newlyIn(before, now map[string]plugged, disks []string) bool {
	for key, d := range now {
		if _, was := before[key]; !was && slices.Contains(disks, d.id) {
			return true
		}
	}
	return false
}

// pluggedIn lists the USB drives in l, named after their pools when they have any.
func pluggedIn(l *Layout) map[string]plugged {
	out := map[string]plugged{}
	for _, d := range l.Disks {
		if d.Kind != "USB" {
			continue
		}
		p := plugged{id: d.ID, system: d.System}
		var names []string
		for _, pool := range l.Pools {
			if slices.Contains(pool.Disks, d.ID) {
				names = append(names, pool.Name)
				p.mounted = p.mounted || pool.Mount != ""
			}
		}
		p.name = strings.Join(names, ", ")
		if p.name == "" {
			p.name = cmp.Or(strings.TrimSpace(d.Model), "USB drive")
		}
		out[d.ID+"/"+d.Serial] = p
	}
	return out
}

// hush keeps the notices about these drives quiet until the given time: a drive whose pool YesNAS deletes becomes empty, which is not someone plugging in an empty drive.
func (s *Service) hush(disks []string, until time.Time) {
	s.usb.mu.Lock()
	defer s.usb.mu.Unlock()
	if s.usb.quiet == nil {
		s.usb.quiet = map[string]time.Time{}
	}
	for _, d := range disks {
		s.usb.quiet[d] = until
	}
}

// autoPools are the storage pools that can be mounted automatically: on any drive that has power, not the system drive, not encrypted (that needs its password), and the file system is recognized.
func autoPools(l *Layout) []Pool {
	system := map[string]bool{}
	for _, d := range l.Disks {
		system[d.ID] = d.System
	}
	var out []Pool
	for _, p := range l.Pools {
		if p.System || p.Kept || p.Enc || len(p.Disks) == 0 || !slices.Contains(mountable, p.FS) {
			continue
		}
		if slices.ContainsFunc(p.Disks, func(id string) bool { return system[id] }) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// watchUSB compares two consecutive drive reads: a newly plugged-in drive with data is mounted and told once mounted, an empty external one prompts to create a storage pool,
// and a USB drive pulled out is told, more urgently when it wasn't ejected or YesNAS started from it.
func (s *Service) watchUSB(l *Layout) {
	u := &s.usb
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.pools == nil {
		u.pools, u.blank, u.mounting, u.tried = map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]struct{}{}
	}
	if u.quiet == nil {
		u.quiet = map[string]time.Time{}
	}
	t := time.Now()
	for d, until := range u.quiet {
		if !t.Before(until) {
			delete(u.quiet, d)
		}
	}
	present := pluggedIn(l)
	now := map[string]bool{}
	for _, p := range autoPools(l) {
		now[p.ID] = true
		if u.pools[p.ID] || p.Mount != "" || p.Doing != "" || u.mounting[p.ID] {
			continue
		}
		if _, done := u.tried[p.ID]; !done {
			u.tried[p.ID], u.mounting[p.ID] = struct{}{}, true
			// told only for a drive just plugged in: not one in at boot, nor one whose pool YesNAS itself just made
			tell := u.ready && newlyIn(u.present, present, p.Disks) && !slices.ContainsFunc(p.Disks, func(d string) bool { return t.Before(u.quiet[d]) })
			go s.mountUSB(p.ID, p.Name, capacity(l, p.Disks), tell)
		}
	}
	for id := range u.pools {
		if !now[id] {
			delete(u.tried, id) // mount again automatically when plugged in again
		}
	}
	u.pools = now

	blank := map[string]bool{}
	for _, d := range l.Disks {
		if d.Kind != "USB" || !d.Empty || d.System {
			continue
		}
		key := d.ID + "/" + d.Serial
		blank[key] = true
		if u.ready && !u.blank[key] && !t.Before(u.quiet[d.ID]) {
			s.rec.Record(events.Info, Removable, detected(cmp.Or(strings.TrimSpace(d.Model), "USB drive"), d.Size))
		}
	}
	u.blank = blank

	if u.ready {
		for key, d := range u.present {
			if _, in := present[key]; in || t.Before(u.quiet[d.id]) {
				continue
			}
			level, msg := unplugged(d)
			s.rec.Record(level, Removable, msg)
		}
	}
	u.present = present
	u.ready = true
}

// mountUSB hands over to the root component to mount, same as clicking "Mount" on the web page.
// A failure is always told; a success only when tell is set, for a drive just plugged in.
func (s *Service) mountUSB(id, name string, size uint64, tell bool) {
	defer func() {
		s.usb.mu.Lock()
		delete(s.usb.mounting, id)
		s.usb.mu.Unlock()
		s.wake()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if s.Fresh != nil && s.Fresh(ctx) {
		// still in setup: try again on a later read, once setup is done
		s.usb.mu.Lock()
		delete(s.usb.tried, id)
		s.usb.mu.Unlock()
		return
	}
	if !HelperReady(ctx) {
		return
	}
	var out struct{ Message string }
	err := AskHelper(ctx, "mount", fmt.Appendf(nil, `{"pool":%q,"auto":true}`, id), &out)
	slog.Info("auto mount", "pool", id, "err", err)
	switch {
	case err == nil && tell:
		s.rec.Record(events.OK, Removable, detected(name, size))
	case err != nil && err.Error() != LeftUnmounted:
		s.rec.Record(events.Warn, Removable, fmt.Sprintf("Couldn't mount drive %s: %s", name, err))
	}
}

// wake makes the drive list be read again immediately.
func (s *Service) wake() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// watchBlocks checks the block devices every two seconds and rereads immediately when a drive is plugged or unplugged, without waiting 30 seconds.
func (s *Service) watchBlocks(ctx context.Context) {
	last := ""
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		entries, err := os.ReadDir("/sys/block")
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		if now := strings.Join(names, " "); now != last {
			if last != "" {
				s.wake()
			}
			last = now
		}
	}
}

// human is a capacity for people to read, e.g. 500 GB, 2 TB.
func human(b uint64) string {
	switch {
	case b >= 1e12:
		return fmt.Sprintf("%.1f TB", float64(b)/1e12)
	case b >= 1e9:
		return fmt.Sprintf("%.0f GB", float64(b)/1e9)
	default:
		return fmt.Sprintf("%.0f MB", float64(b)/1e6)
	}
}
