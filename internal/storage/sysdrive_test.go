package storage

import "testing"

// A drive left with the boot partition of an earlier install, or a YesNAS USB stick not in use, is an ordinary drive; the one the system runs from isn't.
func TestOnlyTheUsedBootDriveIsSystem(t *testing.T) {
	part := func(fs, label, typ string, mounts ...string) Block {
		return Block{Kname: "p", Type: "part", Fstype: fs, Label: label, Parttypename: typ, Mountpoints: mounts}
	}
	disk := func(parts ...Block) Block { return Block{Kname: "d", Type: "disk", Children: parts} }
	cases := []struct {
		name string
		d    Block
		want bool
	}{
		{"running from this drive", disk(part("vfat", "YesNAS", "EFI System", "/run/live/medium"), part("btrfs", "System drive", "")), true},
		{"root on this drive", disk(part("vfat", "", "EFI System", "/boot/efi"), part("ext4", "", "", "/")), true},
		{"old install, nothing mounted", disk(part("vfat", "YesNAS", "EFI System"), part("btrfs", "System Drive", "")), false},
		{"another system's EFI partition", disk(part("vfat", "", "EFI System", ""), part("ntfs", "", "")), false},
		{"USB stick it started from", disk(part("vfat", "YesNAS-USB", "", "/run/live/medium"), part("vfat", "EFI", "EFI (FAT-12/16/32)")), true},
		{"USB stick it didn't start from", disk(part("vfat", "YesNAS-USB", ""), part("vfat", "EFI", "EFI (FAT-12/16/32)")), false},
	}
	for _, c := range cases {
		if got := c.d.System(); got != c.want {
			t.Errorf("%s: System() = %v, want %v", c.name, got, c.want)
		}
	}
}
