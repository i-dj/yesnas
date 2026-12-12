package storage

import "testing"

func TestCapacity(t *testing.T) {
	l := Layout{Disks: []Disk{{ID: "a", Size: 400}, {ID: "b", Size: 410}, {ID: "c", Size: 500}, {ID: "d", Size: 600}, {ID: "x", Size: 1}}}
	all := []string{"a", "b", "c", "d"}
	for _, c := range []struct {
		level string
		n     int
		want  uint64
	}{{"Single drive", 1, 400}, {"RAID 0", 2, 810}, {"RAID 1", 2, 400}, {"RAID 1", 3, 400}, {"RAID 5", 3, 800}, {"RAID 6", 4, 800}} {
		if got := l.capacity(c.level, all[:c.n]); got != c.want {
			t.Error(c, got)
		}
	}
}
