package storage

import "testing"

func TestParseLayout(t *testing.T) {
	blocks, err := parseBlocks([]byte(`{"blockdevices":[
	{"kname":"loop0","type":"loop","size":9,"fstype":"squashfs"},
	{"kname":"nvme0n1","type":"disk","size":100,"tran":"nvme","model":"M","mountpoints":[null],"children":[
		{"kname":"nvme0n1p1","type":"part","size":1,"fstype":"vfat","uuid":"E","parttypename":"EFI System","mountpoints":["/boot/efi"]},
		{"kname":"nvme0n1p2","type":"part","size":99,"fstype":"LVM2_member","mountpoints":[null],"children":[
			{"kname":"dm-0","type":"lvm","size":98,"fstype":"ext4","uuid":"R","mountpoints":["/var/x","/"]}]}]},
	{"kname":"sda","type":"disk","size":50,"rota":true,"fstype":"btrfs","label":"data","uuid":"B","mountpoints":[]},
	{"kname":"sdb","type":"disk","size":50,"rota":true,"fstype":"btrfs","label":"data","uuid":"B","mountpoints":["/mnt/data"]},
	{"kname":"sdc","type":"disk","size":70,"rota":true,"fstype":"linux_raid_member","children":[{"kname":"md0","type":"raid1","size":69,"fstype":"xfs","uuid":"X"}]},
	{"kname":"sdd","type":"disk","size":70,"rota":true,"fstype":"linux_raid_member","children":[{"kname":"md0","type":"raid1","size":69,"fstype":"xfs","uuid":"X"}]},
	{"kname":"sde","type":"disk","size":10,"rota":true},
	{"kname":"sdf","type":"disk","size":80,"rota":true,"fstype":"crypto_LUKS","label":"secret","uuid":"L","children":[
		{"kname":"dm-5","type":"crypt","size":79,"fstype":"btrfs","uuid":"I","mountpoints":["/mnt/s"]},{"kname":"sdf1","type":"part","size":3}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	l := layout(blocks)
	if len(l.Disks) != 7 || l.Disks[0].Kind != "NVMe" || l.Disks[1].Kind != "HDD" {
		t.Errorf("disks = %+v", l.Disks)
	}
	if len(l.Pools) != 4 {
		t.Fatalf("pools = %+v", l.Pools)
	}
	root, data, secret, raid := l.Pools[0], l.Pools[1], l.Pools[2], l.Pools[3]
	if !root.System || root.Mount != "/" {
		t.Errorf("root = %+v", root)
	}
	if data.Size != 100 || len(data.Disks) != 2 || data.Mount != "/mnt/data" {
		t.Errorf("btrfs = %+v", data)
	}
	if !secret.Enc || secret.ID != "L" || secret.Name != "secret" || secret.FS != "btrfs" || secret.Mount != "/mnt/s" {
		t.Errorf("luks = %+v", secret)
	}
	if raid.Size != 69 || len(raid.Disks) != 2 || raid.Mount != "" {
		t.Errorf("raid = %+v", raid)
	}
}
