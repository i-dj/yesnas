package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Array is the current state of an mdadm array, read from sysfs; no root needed.
type Array struct {
	Level    string // raid0 raid1 raid5 raid6
	Action   string // resync recover reshape check repair; empty means idle
	Pct      float64
	Speed    uint64 // bytes/second
	Left     int64  // seconds remaining, 0 means cannot be computed
	Degraded bool
	Disks    int               // number of members the array should have
	Need     uint64            // bytes used on each member
	Mismatch int               // inconsistencies found by the last check
	Members  map[string]string // member device → active / spare / faulty / rebuilding
	Was      int               // member count before expansion, 0 means not expanding
	Leaving  string            // member being replaced
	Joining  string            // new member being written
}

func ReadArray(md string) (a Array, ok bool) {
	dir := "/sys/block/" + md + "/md/"
	a.Level = line(dir + "level")
	if a.Level == "" {
		return a, false
	}
	if s := line(dir + "sync_action"); s != "idle" && s != "frozen" {
		a.Action = s
	}
	var done, total float64
	if n, _ := fmt.Sscanf(line(dir+"sync_completed"), "%f / %f", &done, &total); n == 2 && total > 0 {
		a.Pct = done / total * 100
		if a.Speed = uint64(number(dir+"sync_speed")) << 10; a.Speed > 0 {
			a.Left = int64((total - done) * 512 / float64(a.Speed)) // sectors
		}
	}
	a.Degraded = number(dir+"degraded") > 0
	a.Disks = number(dir + "raid_disks")
	if _, was, ok := strings.Cut(line(dir+"raid_disks"), "("); ok { // during expansion it looks like "4 (3)"
		a.Was, _ = strconv.Atoi(strings.TrimSuffix(was, ")"))
	}
	a.Need = uint64(number(dir+"component_size")) << 10
	a.Mismatch = number(dir + "mismatch_cnt")
	a.Members = map[string]string{}
	devs, _ := filepath.Glob(dir + "dev-*")
	for _, d := range devs {
		state, slot := line(d+"/state"), line(d+"/slot")
		role := "active"
		switch {
		case strings.Contains(state, "faulty"):
			role = "faulty"
		case !strings.Contains(state, "in_sync") && a.Level != "raid0":
			role = "spare"
			if slot != "none" {
				role = "rebuilding"
			}
		}
		name := strings.TrimPrefix(filepath.Base(d), "dev-")
		a.Members[name] = role
		n, err := strconv.Atoi(slot)
		switch {
		case strings.Contains(state, "want_replacement"):
			a.Leaving = name
		case role == "rebuilding", a.Was > 0 && err == nil && n >= a.Was:
			a.Joining = name
		}
	}
	return a, true
}

func line(path string) string {
	b, _ := os.ReadFile(path)
	s, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(s)
}

func number(path string) int {
	// during expansion raid_disks looks like "4 (3)"
	s, _, _ := strings.Cut(line(path), " ")
	n, _ := strconv.Atoi(s)
	return n
}

// btrfsLevel is how btrfs stores data across multiple drives itself; it can be read only after mounting.
func btrfsLevel(uuid string) string {
	dirs, _ := filepath.Glob("/sys/fs/btrfs/" + uuid + "/allocation/data/*/total_bytes")
	for _, d := range dirs {
		if name := levelNames[filepath.Base(filepath.Dir(d))]; name != "" {
			return name
		}
	}
	return "Multiple drives"
}

var levelNames = map[string]string{"raid0": "RAID 0", "raid1": "RAID 1", "raid5": "RAID 5", "raid6": "RAID 6", "raid10": "RAID 10", "single": "Combined capacity"}
