package storage

import "testing"

func TestParseMounts(t *testing.T) {
	got := parseMounts(`29 1 252:0 / / rw - ext4 /dev/mapper/vg-lv rw
30 29 252:0 /x /var/x rw - ext4 /dev/mapper/vg-lv rw
31 29 259:1 / /boot/efi rw - vfat /dev/nvme0n1p1 rw
32 29 259:2 / /boot rw - ext4 /dev/nvme0n1p2 rw
33 29 0:50 / /srv/net/smb_01 rw shared:1 - cifs //10.0.0.2/my\040share rw
34 29 0:22 / /proc rw - proc proc rw
`)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0].ID != "/" || got[0].Name != "System drive" || got[0].Network {
		t.Errorf("root = %+v", got[0])
	}
	if got[1].Name != "my share" || !got[1].Network {
		t.Errorf("share = %+v", got[1])
	}
}
