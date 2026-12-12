package storage

import "testing"

func TestShortestPrefersUserMount(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		// after the USB stick system is saved to a storage pool, the same Btrfs is mounted in several places
		{[]string{"/run/live/yesnas-pool", "/run/live/yesnas-pool/system-docker/btrfs", "/mnt/pool1", "/var/lib/docker"}, "/mnt/pool1"},
		{[]string{"/run/live/yesnas-pool/system-docker/btrfs", "/run/live/yesnas-pool"}, "/run/live/yesnas-pool"},
		{[]string{"/", "/var/lib/docker/btrfs"}, "/"},
		{[]string{"[SWAP]"}, ""},
	}
	for _, c := range cases {
		if got := shortest(c.in); got != c.want {
			t.Errorf("shortest(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	if !better("/mnt/pool1", "/run/live/yesnas-pool") || better("/var/lib/docker", "/mnt/pool1") {
		t.Error("better should put system paths last")
	}
}

func TestAddMountsFromMountinfo(t *testing.T) {
	info := "300 29 0:31 /system-docker/btrfs /run/live/yesnas-pool/system-docker/btrfs rw - btrfs /dev/md127 rw\n" +
		"301 29 0:31 / /mnt/pool1 rw - btrfs /dev/md127 rw\n" +
		"302 29 0:31 / /run/live/yesnas-pool rw - btrfs /dev/md127 rw\n"
	bs := []Block{{Kname: "vdb", Children: []Block{{Kname: "md127", Mountpoints: []string{"/run/live/yesnas-pool/system-docker/btrfs"}}}}}
	addMounts(bs, mountsByDevice(info))
	if got := shortest(bs[0].Children[0].Mountpoints); got != "/mnt/pool1" {
		t.Fatalf("got %q, mounts %v", got, bs[0].Children[0].Mountpoints)
	}
}
