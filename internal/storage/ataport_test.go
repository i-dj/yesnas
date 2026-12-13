package storage

import "testing"

// A SATA drive is numbered by the port it is in, so an empty first port doesn't shift the others.
func TestNumberByPort(t *testing.T) {
	disks := []Disk{{ID: "sda", Kind: "HDD"}, {ID: "sdb", Kind: "SSD"}, {ID: "sdc", Kind: "HDD"}, {ID: "nvme0n1", Kind: "NVMe"}, {ID: "sdd", Kind: "USB"}}
	where := map[string]string{
		"sda":     "/sys/devices/pci0000:00/0000:00:17.0/ata2/host1/target1:0:0/1:0:0:0/block/sda",
		"sdb":     "/sys/devices/pci0000:00/0000:00:17.0/ata3/host2/target2:0:0/2:0:0:0/block/sdb",
		"sdc":     "/sys/devices/pci0000:00/0000:01:00.0/host7/port-7:0/end_device-7:0/target7:0:0/7:0:0:0/block/sdc",
		"nvme0n1": "/sys/devices/pci0000:00/0000:00:1d.0/0000:02:00.0/nvme/nvme0/nvme0n1",
		"sdd":     "/sys/devices/pci0000:00/0000:00:14.0/usb2/2-1/2-1:1.0/host8/target8:0:0/8:0:0:0/block/sdd",
	}
	defer func(f func() map[int]string) { ataPorts = f }(ataPorts)
	ataPorts = func() map[int]string {
		return map[int]string{1: "/sys/devices/pci0000:00/0000:00:17.0", 2: "/sys/devices/pci0000:00/0000:00:17.0", 3: "/sys/devices/pci0000:00/0000:00:17.0"}
	}
	bayNumbers(disks, where)
	want := map[string]string{"sda": "SATA 2", "sdb": "SATA 3", "sdc": "SATA 1", "nvme0n1": "NVMe 1", "sdd": "USB 1"}
	for _, d := range disks {
		if d.Bay != want[d.ID] {
			t.Errorf("%s is %q, want %q", d.ID, d.Bay, want[d.ID])
		}
	}
}

// The kernel counts ports across controllers in the order they start; the board's number counts the chipset's ports first.
func TestNumberByBoardPort(t *testing.T) {
	chipset, card := "/sys/devices/pci0000:00/0000:00:17.0", "/sys/devices/pci0000:00/0000:00:1c.0/0000:03:00.0"
	// the add-on card started first and took ata1-3, so the board's SATA 3 is ata6
	defer func(f func() map[int]string) { ataPorts = f }(ataPorts)
	ataPorts = func() map[int]string {
		return map[int]string{1: card, 2: card, 3: card, 4: chipset, 5: chipset, 6: chipset, 7: chipset}
	}
	disks := []Disk{{ID: "sda", Kind: "SSD"}, {ID: "sdb", Kind: "HDD"}}
	where := map[string]string{
		"sda": chipset + "/ata6/host5/target5:0:0/5:0:0:0/block/sda",
		"sdb": card + "/ata2/host1/target1:0:0/1:0:0:0/block/sdb",
	}
	bayNumbers(disks, where)
	if disks[0].Bay != "SATA 3" || disks[1].Bay != "SATA 6" {
		t.Errorf("got %q and %q, want SATA 3 and SATA 6", disks[0].Bay, disks[1].Bay)
	}
}
