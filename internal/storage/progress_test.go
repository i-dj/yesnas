package storage

import "testing"

func TestReason(t *testing.T) {
	l := Layout{Disks: []Disk{{ID: "nvme1n1", Kind: "NVMe", Bay: "NVMe 1"}, {ID: "nvme1n10", Kind: "NVMe", Bay: "NVMe 9"}, {ID: "sda", Kind: "HDD", Bay: "SATA 1"}}}
	for _, c := range []struct {
		action string
		array  Array
		want   string
	}{
		{"recover", Array{Leaving: "nvme1n1p2", Joining: "sda1"}, "Replacing drive NVMe 1 → SATA 1"},
		{"recover", Array{Joining: "nvme1n10"}, "The original drive failed or is missing. Restoring data to NVMe 9"},
		{"reshape", Array{Joining: "sda", Was: 3, Disks: 4}, "Adding SATA 1, going from 3 to 4 drives"},
	} {
		if got := l.reason(Pool{Action: c.action, array: c.array}); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
