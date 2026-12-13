package pools

import (
	"testing"

	"yesnas/internal/storage"
)

func TestErasable(t *testing.T) {
	part := func(name, uuid, fs string) storage.Block {
		return storage.Block{Kname: name, Type: "part", UUID: uuid, Fstype: fs}
	}
	msr := storage.Block{Kname: "sdc1", Type: "part", Parttypename: "Microsoft reserved"}
	root := part("sda2", "root-1", "ext4")
	root.Mountpoints = []string{"/"}
	lv := storage.Block{Kname: "dm-1", Type: "lvm", UUID: "lvm-1", Fstype: "ext4"}
	pv := storage.Block{Kname: "sde1", Type: "part", UUID: "pv-01", Fstype: "LVM2_member", Children: []storage.Block{lv}}
	disk := func(name string, kids ...storage.Block) storage.Block {
		return storage.Block{Kname: name, Type: "disk", Size: 1, Children: kids}
	}
	md := storage.Block{Kname: "md0", Type: "raid1", UUID: "md-1", Fstype: "ext4"}
	member := func(d string) []storage.Block {
		return []storage.Block{{Kname: d + "1", Type: "part", UUID: "array", Fstype: "linux_raid_member", Children: []storage.Block{md}}}
	}
	tree := []storage.Block{
		disk("sda", part("sda1", "data-on-system", "ext4"), root),
		{Kname: "sdb", Type: "disk", UUID: "btrfs-1", Fstype: "btrfs"},
		disk("sdc", msr, part("sdc2", "ntfs-1", "ntfs")),
		disk("sdd", part("sdd1", "two-1", "ext4"), part("sdd2", "two-2", "")),
		disk("sde", pv),
		disk("sdi", member("sdi")...),
		disk("sdj", member("sdj")...),
		{Kname: "sdk", Type: "disk", UUID: "luks-1", Fstype: "crypto_LUKS", Children: []storage.Block{{Kname: "dm-9", Type: "crypt", UUID: "inner-1", Fstype: "btrfs", Mountpoints: []string{"/mnt/x"}}}},
		{Kname: "sdg", Type: "disk", UUID: "clone-1", Fstype: "ext4"},
		{Kname: "sdh", Type: "disk", UUID: "clone-1", Fstype: "ext4"},
		disk("nvme1n1", storage.Block{Kname: "nvme1n1p1", Type: "part", Fstype: "vfat", Label: "EFI", Parttypename: "EFI System"},
			storage.Block{Kname: "nvme1n1p2", Type: "part", Fstype: "vfat", Label: "YesNAS", UUID: "3333-4444", Mountpoints: []string{"/mnt/pool5"}},
			part("nvme1n1p3", "old-system-pool", "btrfs")),
	}
	for id, want := range map[string]bool{
		"root-1": false, "data-on-system": false, "btrfs-1": true, "ntfs-1": true, "two-1": false, "lvm-1": false, "md-1": true, "luks-1": true, "inner-1": false,
		"old-system-pool": true, // the pool on a drive holding an earlier system: the system goes with it
	} {
		got, err := find(tree, id)
		if err != nil {
			t.Fatal(id, err)
		}
		if err := got.erasable(); (err == nil) != want {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, id := range []string{"", "missing", "pv-01", "clone-1", "array", "../../x"} {
		if _, err := find(tree, id); err == nil {
			t.Errorf("%q accepted", id)
		}
	}
	if blank(tree[1]) || blank(tree[0]) || !blank(disk("sdf")) {
		t.Error("blank")
	}
}

func TestSpec(t *testing.T) {
	ok := spec{"Pool 1", "RAID 5", "btrfs", true, ""}
	if err := ok.check(3); err != nil {
		t.Error(err)
	}
	for _, c := range []struct {
		s spec
		n int
	}{
		{ok, 2}, {ok, 9}, {spec{"a", "RAID 9", "btrfs", false, ""}, 3}, {spec{"a", "Single drive", "zfs", false, ""}, 1},
		{spec{"Pool name too long", "Single drive", "ext4", false, ""}, 1}, {spec{"a\nb", "Single drive", "btrfs", false, ""}, 1}, {spec{"-x", "Single drive", "btrfs", false, ""}, 1},
	} {
		if c.s.check(c.n) == nil {
			t.Errorf("%+v with %d disks accepted", c.s, c.n)
		}
	}
}

func TestParse(t *testing.T) {
	var p storage.PoolInfo
	readScrub("UUID:  x\nScrub started:    Mon Dec  7 04:00:00 2026\nStatus:           running\nBytes scrubbed:   1.00GiB  (12.50%)\nError summary:    no errors found\n", &p)
	if p.Scrub == 0 || !p.Scrubbing || !p.ScrubOK || p.Pct != 12.5 {
		t.Errorf("scrub = %+v", p)
	}
	s := parseSmart([]byte(`{"firmware_version":"F1","smart_status":{"passed":true},"nvme_smart_health_information_log":{"critical_warning":0,"available_spare":100,"available_spare_threshold":10,"percentage_used":3,"data_units_written":2000000,"power_on_hours":5,"power_cycles":6},"nvme_self_test_log":{"current_self_test_operation":{"value":1},"current_self_test_completion_percent":40}}`))
	if s == nil || s.Score != 97 || s.Warn != "" || s.Written != 1024000000000 || s.Testing == nil || *s.Testing != 40 {
		t.Errorf("smart = %+v", s)
	}
	if parseSmart([]byte(`{}`)) != nil {
		t.Error("empty smart accepted")
	}
}

func TestUnique(t *testing.T) {
	tree := []block{
		{Kname: "sda", Type: "disk", Children: []block{{Kname: "sda3", Fstype: "btrfs", Label: "System Drive", UUID: "A"}}},
		{Kname: "sdb", Type: "disk", Children: []block{{Kname: "sdb3", Fstype: "btrfs", Label: "System Drive 2", UUID: "B"}}},
	}
	if x := Unique(tree, "System Drive", ""); x != "System Drive 3" {
		t.Error(x)
	}
	if x := Unique(tree, "System Drive", "sda"); x != "System Drive" {
		t.Error(x)
	}
	// an older install named it with a capital D
	if x := Unique(tree, "System drive", ""); x != "System drive 3" {
		t.Error(x)
	}
}
