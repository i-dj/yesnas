package storage

import (
	"strings"
	"testing"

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
	inside := Pool{ID: "h1", Name: "Data", FS: "ext4", Disks: []string{"sdb"}}

	s.watchUSB(usbLayout(photos, inside)) // already plugged in at boot: no warning
	if len(n) != 0 {
		t.Fatalf("startup noted %v", n)
	}
	s.watchUSB(usbLayout(inside)) // pulled while mounted
	if len(n) != 1 || !strings.Contains(n[0], "was unplugged without ejecting") {
		t.Fatalf("unplug: %v", n)
	}
	s.watchUSB(usbLayout(photos, inside)) // plugged in again (already mounted)
	if len(n) != 2 || !strings.Contains(n[1], "External drive Photos connected (500 GB)") {
		t.Fatalf("plug: %v", n)
	}
	s.markEject("u1")
	s.watchUSB(usbLayout(inside)) // pulled after ejecting: no warning
	if len(n) != 2 {
		t.Fatalf("eject then unplug noted: %v", n)
	}

	// an empty external drive is announced once
	l := usbLayout(inside)
	l.Disks = append(l.Disks, Disk{ID: "sdc", Kind: "USB", Empty: true, Model: "Samsung T7 ", Serial: "S1", Size: 2e12})
	s.watchUSB(l)
	s.watchUSB(l)
	if len(n) != 3 || !strings.Contains(n[2], "empty external drive Samsung T7 (2.0 TB)") {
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
