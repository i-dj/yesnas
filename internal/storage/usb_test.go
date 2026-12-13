package storage

import (
	"slices"
	"testing"
	"time"

	"yesnas/internal/events"
)

type notes []string

func (n *notes) Record(level events.Level, source, msg string) {
	*n = append(*n, string(level)+" "+source+" "+msg)
}

func usbLayout(pools ...Pool) *Layout {
	return &Layout{
		Disks: []Disk{{ID: "sda", Kind: "USB", Size: 500e9}, {ID: "nvme0n1", Kind: "NVMe", System: true}, {ID: "sdb", Kind: "HDD"}},
		Pools: pools,
	}
}

func TestWatchUSB(t *testing.T) {
	var n notes
	s := New(nil, &n, nil)
	photos := Pool{ID: "u1", Name: "Photos", FS: "exfat", Disks: []string{"sda"}, Mount: "/mnt/pool3"}
	inside := Pool{ID: "h1", Name: "Data", FS: "ext4", Disks: []string{"sdb"}, Mount: "/mnt/pool2"}

	s.watchUSB(usbLayout(photos, inside)) // already plugged in at boot
	s.watchUSB(usbLayout(photos, inside))
	if len(n) != 0 {
		t.Fatalf("drives already in noted %v", n)
	}
	gone := usbLayout(inside)
	gone.Disks = gone.Disks[1:]
	s.watchUSB(gone) // pulled without ejecting
	if len(n) != 1 || n[0] != "warn External storage Photos was unplugged without ejecting. Files being written may be incomplete." {
		t.Fatalf("pulled: %v", n)
	}
	s.watchUSB(usbLayout(photos, inside)) // plugged in again: mounted quietly
	ejected := photos
	ejected.Mount = ""
	s.watchUSB(usbLayout(ejected, inside))
	s.watchUSB(gone) // pulled after ejecting
	if len(n) != 2 || n[1] != "info External storage Photos was removed" {
		t.Fatalf("ejected: %v", n)
	}
	n = nil

	// an empty external drive is announced once
	l := usbLayout(inside)
	l.Disks = append(l.Disks, Disk{ID: "sdc", Kind: "USB", Empty: true, Model: "Samsung T7 ", Serial: "S1", Size: 2e12})
	s.watchUSB(l)
	s.watchUSB(l)
	if len(n) != 1 || n[0] != "info External storage USB storage detected\nSamsung T7 · 2.0 TB" {
		t.Fatalf("blank: %v", n)
	}
}

func TestUSBPools(t *testing.T) {
	l := usbLayout(
		Pool{ID: "a", FS: "exfat", Disks: []string{"sda"}},
		Pool{ID: "b", FS: "ext4", Disks: []string{"sdb"}},             // a drive inside the machine is mounted too
		Pool{ID: "c", FS: "exfat", Disks: []string{"sda"}, Enc: true}, // encrypted
		Pool{ID: "d", FS: "swap", Disks: []string{"sda"}},             // unrecognized
		Pool{ID: "e", FS: "ext4", Disks: []string{"sda", "nvme0n1"}},  // spans the system drive
	)
	got := autoPools(l)
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("autoPools = %v", got)
	}
}

// A drive whose pool YesNAS itself deletes turns empty: that is not someone plugging in an empty drive.
func TestQuietWhileChanging(t *testing.T) {
	var n notes
	s := New(nil, &n, nil)
	full := usbLayout(Pool{ID: "u1", Name: "Photos", FS: "exfat", Disks: []string{"sda"}, Mount: "/mnt/pool3"})
	s.watchUSB(full)
	s.hush([]string{"sda"}, time.Now().Add(time.Minute))
	empty := usbLayout()
	empty.Disks[0].Empty, empty.Disks[0].Serial = true, "S0"
	s.watchUSB(empty)
	if len(n) != 0 {
		t.Fatalf("own delete noted %v", n)
	}
}

// Pulling out the USB stick YesNAS started from is told as such; a drive changing pool, as when formatting, is not a drive pulled out.
func TestUnplugged(t *testing.T) {
	var n notes
	s := New(nil, &n, nil)
	boot := &Layout{Disks: []Disk{{ID: "sda", Kind: "USB", Model: "SanDisk ", Serial: "B1", System: true}}}
	s.watchUSB(boot)
	s.watchUSB(&Layout{})
	if len(n) != 1 || n[0] != "warn External storage SanDisk, the USB stick YesNAS started from, was removed. Plug it back in before restarting." {
		t.Fatalf("boot stick: %v", n)
	}
	n = nil
	s.watchUSB(usbLayout(Pool{ID: "old", Name: "A", FS: "exfat", Disks: []string{"sda"}, Mount: "/mnt/pool3"}))
	s.watchUSB(usbLayout(Pool{ID: "new", Name: "B", FS: "ext4", Disks: []string{"sda"}, Mount: "/mnt/pool3"}))
	if len(n) != 0 {
		t.Fatalf("new pool on the same drive noted %v", n)
	}
	// a drive YesNAS itself is changing may drop out for a moment
	s.hush([]string{"sda"}, time.Now().Add(time.Minute))
	l := usbLayout()
	l.Disks = l.Disks[1:]
	s.watchUSB(l)
	if len(n) != 0 {
		t.Fatalf("own change noted %v", n)
	}
}

// Only a USB drive that wasn't in at the last read counts as just plugged in.
func TestNewlyIn(t *testing.T) {
	before := pluggedIn(usbLayout())
	after := pluggedIn(&Layout{Disks: []Disk{{ID: "sda", Kind: "USB"}, {ID: "sdc", Kind: "USB", Serial: "S2"}, {ID: "sdb", Kind: "HDD"}}})
	if newlyIn(before, after, []string{"sda"}) || newlyIn(before, after, []string{"sdb"}) || !newlyIn(before, after, []string{"sdc"}) {
		t.Fatal("newlyIn")
	}
	// another drive took the same number
	swapped := pluggedIn(&Layout{Disks: []Disk{{ID: "sda", Kind: "USB", Serial: "X9"}}})
	if !newlyIn(before, swapped, []string{"sda"}) {
		t.Fatal("same number, other drive")
	}
}

// Ejecting in YesNAS powers the drive off, so it drops out while its pool still looked mounted: that is not unplugging without ejecting.
func TestEjectIsQuiet(t *testing.T) {
	s := New(nil, nil, nil)
	s.layout.Store(usbLayout(Pool{ID: "u1", Name: "YesNAS-USB", FS: "exfat", Disks: []string{"sda"}, Mount: "/mnt/pool3"}))
	if got := s.changing("eject", request{Pool: "u1"}); !slices.Contains(got, "sda") {
		t.Fatalf("eject changes %v", got)
	}
}

// A hot spare taking a failed drive's place is logged, and so is the end of the rebuild.
func TestSpareTakesOver(t *testing.T) {
	var n notes
	s := New(nil, &n, nil)
	disks := []Disk{{ID: "sda", Bay: "SATA 1"}, {ID: "sdb", Bay: "SATA 2"}, {ID: "sdc", Bay: "SATA 3"}}
	before := &Layout{Disks: disks, Pools: []Pool{{ID: "p", Name: "Pool 1", Disks: []string{"sda", "sdb"}, Spare: "sdc"}}}
	during := Layout{Disks: disks, Pools: []Pool{{ID: "p", Name: "Pool 1", Disks: []string{"sda", "sdc"}, Degraded: true, Action: "recover"}}}
	s.alert(before, during)
	if len(n) != 2 || n[1] != "warn Storage Hot spare SATA 3 took over in Pool 1. Rebuilding now" {
		t.Fatalf("take over: %v", n)
	}
	n = nil
	s.alert(&during, Layout{Disks: disks, Pools: []Pool{{ID: "p", Name: "Pool 1", Disks: []string{"sda", "sdc"}}}})
	if len(n) != 1 || n[0] != "ok Storage Pool 1 finished rebuilding and is protected again" {
		t.Fatalf("rebuilt: %v", n)
	}
}
