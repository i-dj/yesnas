package storage

import "testing"

// The FAT partition of a system installed on a drive belongs to that system: it isn't a storage pool, so it is never mounted on its own,
// and setup still sees the drive as holding YesNAS.
func TestInstalledSystemPartitionIsNotAPool(t *testing.T) {
	drive := Block{Kname: "nvme1n1", Type: "disk", Tran: "nvme", Children: []Block{
		{Kname: "nvme1n1p1", Type: "part", Fstype: "vfat", Label: "EFI", UUID: "1111-2222", Parttypename: "EFI System"},
		{Kname: "nvme1n1p2", Type: "part", Fstype: "vfat", Label: "YesNAS", UUID: "3333-4444"},
		{Kname: "nvme1n1p3", Type: "part", Fstype: "btrfs", Label: "Data", UUID: "0b4c8f2e-1d6a-4e7b-9c3f-5a2d8e6f1b0c"},
	}}
	l := layout([]Block{drive})
	if len(l.Pools) != 1 || l.Pools[0].Name != "Data" {
		t.Fatalf("pools = %+v, want only Data", l.Pools)
	}
	if l.Disks[0].System {
		t.Fatal("a system installed on a drive the computer didn't start from isn't the system drive")
	}
}
