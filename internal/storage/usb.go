package storage

import (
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

// Drives: found as soon as they appear, ones with data are mounted automatically, and a warning is shown when one is pulled without ejecting.
// This covers drives inside the machine and plugged in alike; a pool the user unmounted stays unmounted (the root component remembers it).

// Removable is the source of external drive events in the log; the web page shows a prompt based on it.
const Removable = "External storage"

// LeftUnmounted is the root component's answer to an automatic mount of a pool the user unmounted.
const LeftUnmounted = "Left unmounted by the user"

// file systems that can be mounted directly, same as the root component
var mountable = []string{"ext4", "ext3", "xfs", "btrfs", "f2fs", "ntfs", "exfat", "vfat"}

type usbState struct {
	mu       sync.Mutex
	ready    bool                // the first drive read is done; ones already plugged in before are not announced
	pools    map[string]usbSeen  // storage pool number → what it looked like last time
	blank    map[string]bool     // empty USB drives (number + serial number)
	ejecting map[string]bool     // being ejected; no warning when pulled
	mounting map[string]bool     // being mounted automatically
	tried    map[string]struct{} // already automatically mounted since this plug-in (not mounted again after unmount)
}

type usbSeen struct {
	name    string
	mounted bool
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

// watchUSB compares two consecutive drive reads: a newly plugged-in drive with data is mounted, an empty one prompts to create a storage pool, and a mounted one that is pulled triggers a warning.
func (s *Service) watchUSB(l *Layout) {
	u := &s.usb
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.pools == nil {
		u.pools, u.blank, u.ejecting, u.mounting, u.tried = map[string]usbSeen{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]struct{}{}
	}
	sizes, usb := map[string]uint64{}, map[string]bool{}
	for _, d := range l.Disks {
		sizes[d.ID], usb[d.ID] = d.Size, d.Kind == "USB"
	}
	now := map[string]usbSeen{}
	for _, p := range autoPools(l) {
		now[p.ID] = usbSeen{p.Name, p.Mount != ""}
		if _, ok := u.pools[p.ID]; ok {
			continue
		}
		// newly plugged in (or already plugged in when the program started)
		var size uint64
		for _, id := range p.Disks {
			size += sizes[id]
		}
		ext := slices.ContainsFunc(p.Disks, func(id string) bool { return usb[id] })
		switch {
		case p.Mount != "":
			if u.ready {
				s.rec.Record(events.OK, Removable, connected(p.Name, size, ext))
			}
		case p.Doing == "" && !u.mounting[p.ID]:
			if _, done := u.tried[p.ID]; !done {
				u.tried[p.ID], u.mounting[p.ID] = struct{}{}, true
				go s.mountUSB(p.ID, p.Name, size, u.ready, ext)
			}
		}
	}
	for id, was := range u.pools {
		if _, ok := now[id]; ok {
			continue
		}
		delete(u.tried, id) // mount again automatically when plugged in again
		switch {
		case u.ejecting[id]:
			delete(u.ejecting, id)
		case was.mounted:
			s.rec.Record(events.Warn, Removable, fmt.Sprintf("%s was unplugged without ejecting. Files being written may be incomplete.", was.name))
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
		if u.ready && !u.blank[key] {
			s.rec.Record(events.Info, Removable, fmt.Sprintf("An empty external drive %s (%s) was connected. You can create a storage pool on it in Storage.", strings.TrimSpace(d.Model), human(d.Size)))
		}
	}
	u.blank = blank
	u.ready = true
}

// mountUSB hands over to the root component to mount, same as clicking "Mount" on the web page.
func (s *Service) mountUSB(id, name string, size uint64, tell, ext bool) {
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
	case err != nil && err.Error() == LeftUnmounted:
	case err != nil:
		s.rec.Record(events.Warn, Removable, fmt.Sprintf("Couldn't mount drive %s: %s", name, err))
	case tell:
		s.rec.Record(events.OK, Removable, connected(name, size, ext))
	}
}

// connected is the notice for a drive that appeared and is mounted.
func connected(name string, size uint64, ext bool) string {
	if ext {
		return fmt.Sprintf("External drive %s connected (%s)", name, human(size))
	}
	return fmt.Sprintf("Drive %s connected (%s)", name, human(size))
}

// ejecting records the storage pools being ejected, so no warning is shown when they are pulled.
func (s *Service) markEject(id string) {
	s.usb.mu.Lock()
	defer s.usb.mu.Unlock()
	if s.usb.ejecting == nil {
		s.usb.ejecting = map[string]bool{}
	}
	s.usb.ejecting[id] = true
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
