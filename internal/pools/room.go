package pools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"yesnas/internal/storage"
)

// Making room for the system on the drive that holds the pool the system is saved on:
// the pool and its partition give up the system's space at the end of the drive, and the boot and system partitions go there.

const (
	mib        = 1 << 20
	roomSpare  = 2 << 30 // the pool keeps at least this much free after giving up the space
	sectorSize = 512     // sfdisk counts in 512-byte sectors
)

// roomNeed is the space the boot and system partitions take, with a little for alignment.
func roomNeed(size uint64) uint64 {
	system := uint64(4096)
	if size < 32e9 {
		system = 2048
	}
	return (64 + system + 2) * mib
}

var (
	errNotKept = errors.New("The system isn't saved on a pool yet")
	errNotHere = errors.New("The system isn't saved on this drive")
)

// keptOn finds the pool the system is saved on, if it is a plain partition on drive d.
func keptOn(tree []block, d block) (*target, error) {
	uuid := storage.KeptPool()
	if uuid == "" {
		return nil, errNotKept
	}
	t, err := find(tree, uuid)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(t.members, func(m member) bool { return m.disk.Kname == d.Kname }) {
		return nil, errNotHere
	}
	if len(t.members) == 1 && t.members[0].node.Type == "disk" {
		return nil, errors.New("The pool uses the whole drive and has no partition table")
	}
	if len(t.members) != 1 || t.md != "" || t.enc || t.fs != "btrfs" || t.members[0].node.Type != "part" || len(t.mounts) == 0 {
		return nil, errors.New("Only a Btrfs pool on one partition, not encrypted, can make room for the system")
	}
	if d.Tran == "usb" || d.Pttype != "gpt" {
		return nil, errors.New("Only an internal drive with a GPT partition table can make room for the system")
	}
	return t, nil
}

// MakeRoom says whether the system can be installed on drive d by taking space from the pool the system is saved on there;
// when that pool is on d but can't, why says the reason. Both are empty for a drive without that pool.
func MakeRoom(tree []block, d block) (ok bool, why string) {
	t, err := keptOn(tree, d)
	if errors.Is(err, errNotKept) || errors.Is(err, errNotHere) {
		return false, ""
	}
	if err != nil {
		return false, err.Error()
	}
	var st syscall.Statfs_t
	if syscall.Statfs(t.mounts[0], &st) != nil || st.Bavail*uint64(st.Bsize) < roomNeed(d.Size)+roomSpare {
		return false, "The pool doesn't have enough free space to make room for the system"
	}
	return true, ""
}

type table struct {
	PartitionTable struct {
		Label      string   `json:"label"`
		LastLBA    uint64   `json:"lastlba"`
		SectorSize uint64   `json:"sectorsize"`
		Partitions []ptPart `json:"partitions"`
	} `json:"partitiontable"`
}

type ptPart struct {
	Node  string `json:"node"`
	Start uint64 `json:"start"`
	Size  uint64 `json:"size"`
}

func readTable(ctx context.Context, disk string) (*table, error) {
	out, err := exec.CommandContext(ctx, "sfdisk", "--json", "/dev/"+disk).Output()
	if err != nil {
		return nil, errors.New("Couldn't read the drive's partition table")
	}
	var t table
	if err := json.Unmarshal(out, &t); err != nil {
		return nil, err
	}
	if s := t.PartitionTable.SectorSize; s != 0 && s != sectorSize {
		return nil, fmt.Errorf("Drives with %d-byte sectors aren't supported yet", s)
	}
	return &t, nil
}

var partNumber = regexp.MustCompile(`(\d+)$`)

// makeRoom shrinks the pool the system is saved on, and its partition, so the boot and system partitions fit at the end of drive d.
// It returns the new boot and system partitions. The pool's files stay; only free space is given up.
func makeRoom(ctx context.Context, tree []block, d block) (efiDev, sysDev string, err error) {
	t, err := keptOn(tree, d)
	if err != nil {
		return "", "", err
	}
	node := "/dev/" + t.members[0].node.Kname
	pt, err := readTable(ctx, d.Kname)
	if err != nil {
		return "", "", err
	}
	parts := pt.PartitionTable.Partitions
	at := slices.IndexFunc(parts, func(p ptPart) bool { return p.Node == node })
	if at < 0 || pt.PartitionTable.Label != "gpt" {
		return "", "", errors.New("Couldn't find the pool's partition in the drive's partition table")
	}
	p := parts[at]
	for _, o := range parts {
		if o.Start > p.Start {
			return "", "", errors.New("The pool isn't the last partition on the drive, so it can't make room for the system")
		}
	}
	// the backup partition table takes the last 33 sectors
	end := pt.PartitionTable.LastLBA + 1
	free := (end - (p.Start + p.Size)) * sectorSize
	need := roomNeed(d.Size)
	if free < need {
		give := (need - free + mib - 1) / mib * mib
		var st syscall.Statfs_t
		if err := syscall.Statfs(t.mounts[0], &st); err != nil {
			return "", "", err
		}
		if st.Bavail*uint64(st.Bsize) < give+roomSpare {
			return "", "", errors.New("The pool doesn't have enough free space to make room for the system")
		}
		size := (p.Size*sectorSize - give) / mib * mib // in bytes, whole MiB
		// first the file system, which moves its data off the end; if this fails, nothing has changed yet
		id, err := devID(ctx, t.mounts[0], node)
		if err != nil {
			return "", "", err
		}
		if err := run(ctx, "btrfs", "filesystem", "resize", fmt.Sprintf("%s:%d", id, size), t.mounts[0]); err != nil {
			return "", "", fmt.Errorf("Couldn't shrink the pool: %w", err)
		}
		// then the partition: the drive is in use, so write the table and tell the kernel the new size of this one partition
		n := partNumber.FindString(node)
		if err := sfdisk(ctx, fmt.Sprintf(", %d\n", size/sectorSize), "--no-reread", "--no-tell-kernel", "--force", "-N", n, "/dev/"+d.Kname); err != nil {
			return "", "", err
		}
		if err := run(ctx, "partx", "--update", "--nr", n, "/dev/"+d.Kname); err != nil {
			return "", "", err
		}
	}
	before := map[string]bool{}
	for _, o := range parts {
		before[o.Node] = true
	}
	system := (need/mib - 64 - 2)
	script := fmt.Sprintf("size=64MiB, type=C12A7328-F81F-11D2-BA4B-00A0C93EC93B, name=EFI\nsize=%dMiB, type=EBD0A0A2-B9E5-4433-87C0-68B6B72699C7, name=YesNAS\n", system)
	if err := sfdisk(ctx, script, "--append", "--no-reread", "--no-tell-kernel", "--force", "/dev/"+d.Kname); err != nil {
		return "", "", err
	}
	pt, err = readTable(ctx, d.Kname)
	if err != nil {
		return "", "", err
	}
	var added []ptPart
	for _, o := range pt.PartitionTable.Partitions {
		if !before[o.Node] {
			added = append(added, o)
		}
	}
	if len(added) != 2 {
		return "", "", errors.New("The boot partitions weren't created")
	}
	// the boot partition comes first on the drive
	slices.SortFunc(added, func(a, b ptPart) int { return cmp.Compare(a.Start, b.Start) })
	for _, o := range added {
		_ = run(ctx, "partx", "--add", "--nr", partNumber.FindString(o.Node), "/dev/"+d.Kname)
		if err := waitPart(ctx, o.Node); err != nil {
			return "", "", err
		}
	}
	return added[0].Node, added[1].Node, nil
}

// devID is the Btrfs device id of a partition in the file system mounted at dir.
func devID(ctx context.Context, dir, node string) (string, error) {
	out, err := exec.CommandContext(ctx, "btrfs", "filesystem", "show", "--raw", dir).Output()
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "devid" && f[len(f)-1] == node {
			return f[1], nil
		}
	}
	if real, err := os.Readlink(node); err == nil && real != "" {
		return devID(ctx, dir, real)
	}
	return "", errors.New("Couldn't find the pool's partition in its file system")
}
