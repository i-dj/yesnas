package pools

import "testing"

func TestTaken(t *testing.T) {
	enc := block{Kname: "nvme1n1", Type: "disk", Fstype: "crypto_LUKS", Label: "Photos", UUID: "a", Children: []block{{Kname: "dm-0", Type: "crypt", Fstype: "btrfs", Label: "Photos", UUID: "b"}}}
	raid := func(disk string) block {
		return block{Kname: disk, Type: "disk", Children: []block{{Kname: disk + "p1", Type: "part", Fstype: "linux_raid_member", Label: "yesnas:Backup", UUID: "m", Children: []block{{Kname: "md0", Type: "raid1", Fstype: "ext4", Label: "Backup", UUID: "c"}}}}}
	}
	tree := []block{enc, raid("sda"), raid("sdb")}
	for _, c := range []struct {
		name, self string
		bad        bool
	}{
		{"Photos", "", true},
		{"Photos", "a", false}, // rename itself
		{"Backup", "", true},
		{"Backup", "c", false}, // the array appears under both drives; skip both
		{"Backup", "a", true},
		{"yesnas:Backup", "", false},
		{"New", "", false},
	} {
		if err := taken(tree, c.name, c.self); (err != nil) != c.bad {
			t.Errorf("taken(%q, %q) = %v", c.name, c.self, err)
		}
	}
}
