package storage

import (
	"slices"
	"testing"
)

func TestKept(t *testing.T) {
	for _, c := range [][3]string{
		{"active 1b62 .yesnas/system\n", "", "1b62"},
		{"temporary\n", "", ""},
		{"temporary\n", "2c73 .yesnas/system\n", "2c73"},
		{"unavailable\n", "", ""},
		{"", "", ""},
	} {
		if got := kept(c[0], c[1]); got != c[2] {
			t.Errorf("kept(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestInstallable(t *testing.T) {
	part := func(fs, uuid string, mounts ...string) Block {
		return Block{Type: "part", Fstype: fs, UUID: uuid, Mountpoints: mounts}
	}
	windows := Block{Kname: "nvme0n1", Type: "disk", Size: 500e9, Children: []Block{{Type: "part", Fstype: "vfat", Parttypename: "EFI System"}, part("ntfs", "A")}}
	stick := Block{Kname: "sda", Type: "disk", Tran: "usb", Size: 32e9, Children: []Block{{Type: "part", Fstype: "vfat", Size: 1e9, Mountpoints: []string{"/run/live/usb"}}}}
	root := Block{Type: "disk", Size: 500e9, Children: []Block{part("ext4", "B", "/")}}
	raid := Block{Type: "disk", Size: 500e9, Fstype: "linux_raid_member", Children: []Block{{Type: "raid1", Fstype: "btrfs"}}}
	one := Block{Type: "disk", Size: 500e9, Fstype: "btrfs", UUID: "C", Mountpoints: []string{"/mnt/pool1"}}
	two := Block{Type: "disk", Size: 500e9, Fstype: "btrfs", UUID: "C"}
	tree := []Block{windows, stick, root, raid, one, two}
	for i, want := range []bool{true, false, false, false, false, false} {
		if got := tree[i].Installable(tree); got != want {
			t.Errorf("disk %d: %v, want %v", i, got, want)
		}
	}
	if (Block{Type: "disk", Size: 4e9}).Installable(nil) {
		t.Error("too small to install on")
	}
	if d, ok := BootDisk(tree); !ok || d.Kname != "sda" || d.Spare() < 30e9 {
		t.Errorf("boot disk %v %v", d.Kname, d.Spare())
	}
	if (Block{Type: "disk", Size: 8e9, Children: stick.Children}).Spare() != 0 {
		t.Error("spare space too small")
	}
}

// A drive or USB stick with YesNAS that the system didn't start from shows its data: a stick's FAT partition, but not the EFI partition or an installed system's FAT partition.
func TestOtherBootDisk(t *testing.T) {
	l := layout([]Block{{Kname: "sda", Type: "disk", Children: []Block{
		{Kname: "sda1", Type: "part", Fstype: "vfat", Label: "EFI", Parttypename: "EFI System"},
		{Kname: "sda2", Type: "part", Fstype: "vfat", Label: "YesNAS", UUID: "B"},
		{Kname: "sda3", Type: "part", Fstype: "btrfs", Label: "Data", UUID: "C"},
	}}})
	l.Pools = append(l.Pools, layout([]Block{{Kname: "sdb", Type: "disk", Children: []Block{{Kname: "sdb1", Type: "part", Fstype: "vfat", Label: "YesNAS-USB", UUID: "D"}}}}).Pools...)
	var ids []string
	for _, p := range l.Pools {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []string{"C", "D"}) {
		t.Error(ids)
	}
}
