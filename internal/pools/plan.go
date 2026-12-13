package pools

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"yesnas/internal/storage"
)

type block = storage.Block

// member is a drive used by a storage pool; node is the device actually used on the drive (the whole drive or a partition).
type member struct{ disk, node block }

// usb means the drives the storage pool is on are all USB external drives.
func (t *target) usb() bool {
	for _, m := range t.members {
		if m.disk.Tran != "usb" {
			return false
		}
	}
	return len(t.members) > 0
}

// target is the storage pool to operate on, from outside in: drive → array (optional) → encryption (optional) → file system.
type target struct {
	uuid, label, fs string
	dev             string // the device the storage pool is on, such as nvme0n1, md127
	md              string // empty when it is not an array
	enc             bool
	inner           string // the device after unlocking, such as dm-1
	members         []member
	mounts          []string
}

var (
	validUUID = regexp.MustCompile(`^[0-9A-Za-z-]{4,64}$`)
	validName = regexp.MustCompile(`^[\p{L}\p{N}]([\p{L}\p{N} ._-]*[\p{L}\p{N}._-])?$`)
)

// The length limit of checkName comes from the file system label: 16 bytes for ext4 and 47 bytes for the encryption layer.
func checkName(name, fs string) error {
	limit := 45
	if fs == "ext4" {
		limit = 16
	}
	if !validName.MatchString(name) {
		return errors.New("Names can only contain letters, numbers, spaces, and . _ -")
	}
	if len(name) > limit {
		return fmt.Errorf("The name is too long. Use up to %d letters or %d Chinese characters.", limit, limit/3)
	}
	return nil
}

// taken checks whether the name is used by another storage pool; self is the storage pool being renamed or formatted, which does not count.
// The outer layer of an encrypted storage pool and the file system inside use the same name, and an array appears once under each member drive, so itself is skipped by subtree.
func taken(tree []block, name, self string) error {
	var walk func(b block) bool
	walk = func(b block) bool {
		if self != "" && b.UUID == self {
			return false
		}
		if b.Label == name && slices.Contains([]string{"btrfs", "ext4", "crypto_LUKS"}, b.Fstype) {
			return true
		}
		return slices.ContainsFunc(b.Children, walk)
	}
	for _, d := range tree {
		if !d.System() && walk(d) {
			return errors.New("A pool with this name already exists")
		}
	}
	return nil
}

// Unique adds a number when name is used by another storage pool; disk is the drive to be wiped, and what is on it does not count.
// Unlike taken, drives with YesNAS installed count, and case is ignored: an older install named its pool System Drive.
func Unique(tree []storage.Block, name, disk string) string {
	others := slices.DeleteFunc(slices.Clone(tree), func(b block) bool { return b.Kname == disk })
	var used func(b block, n string) bool
	used = func(b block, n string) bool {
		if strings.EqualFold(b.Label, n) && slices.Contains([]string{"btrfs", "ext4", "crypto_LUKS"}, b.Fstype) {
			return true
		}
		return slices.ContainsFunc(b.Children, func(c block) bool { return used(c, n) })
	}
	out := name
	for n := 2; n < 100 && slices.ContainsFunc(others, func(b block) bool { return used(b, out) }); n++ {
		out = fmt.Sprintf("%s %d", name, n)
	}
	return out
}

func find(tree []block, uuid string) (*target, error) {
	if !validUUID.MatchString(uuid) {
		return nil, errors.New("This pool doesn't have a reliable ID, so it can't be changed")
	}
	t := &target{uuid: uuid}
	nodes := map[string]block{}
	for _, disk := range tree {
		var walk func(b, parent block)
		walk = func(b, parent block) {
			if b.UUID == uuid {
				m := member{disk, b}
				if strings.HasPrefix(b.Type, "raid") {
					t.md, m.node = b.Kname, parent
				}
				nodes[b.Kname] = b
				t.members = append(t.members, m)
			}
			for _, c := range b.Children {
				walk(c, b)
			}
		}
		walk(disk, block{})
	}
	if len(nodes) == 0 {
		return nil, errors.New("Pool not found. Refresh and try again.")
	}
	for _, b := range nodes {
		t.dev, t.label, t.fs = b.Kname, b.Label, b.Fstype
		if b.Fstype == "crypto_LUKS" && b.Type != "crypt" {
			t.enc, t.fs = true, ""
			if len(b.Children) == 1 && b.Children[0].Type == "crypt" {
				b = b.Children[0]
				t.inner, t.fs = b.Kname, b.Fstype
			}
		}
		if len(b.Children) > 0 || !t.enc && slices.Contains([]string{"", "swap", "LVM2_member", "linux_raid_member", "crypto_LUKS"}, t.fs) {
			return nil, errors.New("This pool can't be changed")
		}
		for _, m := range b.Mountpoints {
			if m != "" && !slices.Contains(t.mounts, m) {
				t.mounts = append(t.mounts, m)
			}
		}
	}
	// btrfs can span several drives; for other file systems, a duplicate ID means one is a cloned drive, and it is unclear which to operate on
	if len(nodes) > 1 && (t.fs != "btrfs" || t.enc || t.md != "") {
		return nil, errors.New("Two partitions have the same ID (possibly a cloned drive). Unplug one of them first.")
	}
	return t, nil
}

// erasable confirms that wiping these drives loses the data of only this one storage pool.
func (t *target) erasable() error {
	for _, m := range t.members {
		if m.disk.System() {
			return errors.New("This is the system drive and can't be erased")
		}
		if m.disk.Type != "disk" || m.disk.Ro {
			return fmt.Errorf("%s can't be written to", m.disk.Kname)
		}
		if t.md != "" && (m.node.Fstype != "linux_raid_member" || len(m.node.Children) != 1) {
			return errors.New("This array has an unusual layout and can't be erased")
		}
		if m.node.Kname == m.disk.Kname {
			continue
		}
		direct := false
		for _, part := range m.disk.Children {
			switch {
			case part.Kname == m.node.Kname && part.Type == "part":
				direct = true
			case part.Parttypename != "Microsoft reserved" && !leftover(part):
				return fmt.Errorf("Drive %s has other partitions, so it can't be erased for safety", m.disk.Kname)
			}
		}
		if !direct {
			return errors.New("Erasing pools on LVM isn't supported yet")
		}
	}
	return nil
}

// leftover is a boot partition of a system on a drive the computer didn't start from: its EFI partition or its YesNAS partition.
func leftover(b block) bool {
	return b.Type == "part" && (b.Parttypename == "EFI System" || strings.HasPrefix(b.Parttypename, "EFI (") || b.Fstype == "vfat" && b.Label == "YesNAS")
}

func blank(b block) bool { return b.Type == "disk" && !b.Ro && b.Empty() && !b.System() }

// pick takes out the empty drives to use, in the same order and number as names.
func pick(tree []block, names []string) ([]block, error) {
	var out []block
	for i, name := range names {
		at := slices.IndexFunc(tree, func(b block) bool { return b.Kname == name })
		if at < 0 || slices.Contains(names[:i], name) {
			return nil, errors.New("The selected drive wasn't found. Refresh and try again.")
		}
		if !blank(tree[at]) {
			return nil, fmt.Errorf("Drive %s isn't empty", name)
		}
		out = append(out, tree[at])
	}
	return out, nil
}

// levels is the number of drives each type needs.
var levels = map[string]struct {
	raid     string
	min, max int
}{
	"Single drive": {"", 1, 1},
	"RAID 0":       {"0", 2, 8},
	"RAID 1":       {"1", 2, 4},
	"RAID 5":       {"5", 3, 8},
	"RAID 6":       {"6", 4, 8},
}

// spec is a storage pool to create.
type spec struct {
	name, level, fs string
	enc             bool
	dir             string // mount directory kept when formatting
}

func (s spec) check(disks int) error {
	lv, ok := levels[s.level]
	switch {
	case !ok:
		return errors.New("Unknown RAID type")
	case disks < lv.min:
		return fmt.Errorf("%s needs at least %d drives", s.level, lv.min)
	case disks > lv.max:
		return fmt.Errorf("%s supports up to %d drives", s.level, lv.max)
	case s.fs != "btrfs" && s.fs != "ext4":
		return errors.New("Only Btrfs and ext4 file systems are supported")
	}
	return checkName(s.name, s.fs)
}
