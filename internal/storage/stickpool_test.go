package storage

import "testing"

func TestUnusedStickShowsItsFiles(t *testing.T) {
	stick := Block{Kname: "sdf", Type: "disk", Tran: "usb", Children: []Block{
		{Kname: "sdf1", Type: "part", Fstype: "vfat", Label: "YesNAS-USB", UUID: "AB12-CD34", Parttypename: "W95 FAT32 (LBA)"},
		{Kname: "sdf2", Type: "part", Fstype: "vfat", Label: "EFI", UUID: "EF00-0001", Parttypename: "EFI (FAT-12/16/32)"},
	}}
	l := layout([]Block{stick})
	if len(l.Pools) != 1 || l.Pools[0].ID != "AB12-CD34" || l.Pools[0].System {
		t.Fatalf("pools = %+v, want only the stick's own partition", l.Pools)
	}
	if got := autoPools(&l); len(got) != 1 {
		t.Fatalf("usb pools = %+v, want the stick's partition to be mounted like any USB drive", got)
	}
}

// A Ventoy stick carries its own EFI partition; that doesn't make it a system drive, so its data partition is mounted when plugged in.
func TestVentoyStickIsMounted(t *testing.T) {
	for _, typ := range []string{"EFI System", "EFI (FAT-12/16/32)"} {
		stick := Block{Kname: "sdg", Type: "disk", Tran: "usb", Children: []Block{
			{Kname: "sdg1", Type: "part", Fstype: "exfat", Label: "Ventoy", UUID: "4E21-0000"},
			{Kname: "sdg2", Type: "part", Fstype: "vfat", Label: "VTOYEFI", UUID: "223C-F3F8", Parttypename: typ},
		}}
		l := layout([]Block{stick})
		got := autoPools(&l)
		if len(got) != 1 || got[0].Name != "Ventoy" {
			t.Errorf("%s: usb pools = %+v, want Ventoy", typ, got)
		}
	}
}
