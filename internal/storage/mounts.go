package storage

import (
	"cmp"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// network storage that has not responded after probeTimeout is treated as offline.
const probeTimeout = 2 * time.Second

var (
	localFS   = []string{"ext4", "ext3", "xfs", "btrfs", "zfs", "ntfs3", "fuseblk", "exfat", "f2fs"}
	networkFS = []string{"cifs", "smb3", "nfs", "nfs4"}
	unescape  = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
)

func mounts(file string) ([]Volume, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return parseMounts(string(b)), nil
}

// parseMounts keeps only the shortest mount path per device (bind mounts and subvolumes are not counted twice) and skips boot partitions.
func parseMounts(info string) []Volume {
	bySource := map[string]Volume{}
	for line := range strings.Lines(info) {
		left, right, ok := strings.Cut(line, " - ")
		l, r := strings.Fields(left), strings.Fields(right)
		if !ok || len(l) < 5 || len(r) < 2 {
			continue
		}
		v := Volume{ID: unescape.Replace(l[4]), FS: r[0], Source: unescape.Replace(r[1])}
		v.Network = slices.Contains(networkFS, v.FS)
		if !v.Network && !slices.Contains(localFS, v.FS) || v.ID == "/boot" || strings.HasPrefix(v.ID, "/boot/") {
			continue
		}
		v.Name = displayName(v)
		if old, dup := bySource[v.Source]; !dup || len(v.ID) < len(old.ID) {
			bySource[v.Source] = v
		}
	}
	out := make([]Volume, 0, len(bySource))
	for _, v := range bySource {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b Volume) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func displayName(v Volume) string {
	switch {
	case v.ID == "/":
		return "System drive"
	case v.Network: // the mount directory is often a random number; the share name is easier to recognize
		return path.Base(strings.TrimRight(v.Source, "/"))
	default:
		return path.Base(v.ID)
	}
}

// prober queries capacity. Disconnected network storage makes statfs hang forever, so it runs in the background with a time limit,
// and does not start a new one until the last one returns, so hung threads do not pile up.
type prober struct{ pending map[string]chan Volume }

func (p *prober) probe(v Volume) Volume {
	if !v.Network {
		return statfs(v)
	}
	ch, waiting := p.pending[v.ID]
	if !waiting {
		ch = make(chan Volume, 1)
		go func() { ch <- statfs(v) }()
	}
	select {
	case done := <-ch:
		delete(p.pending, v.ID)
		return done
	case <-time.After(probeTimeout):
		if p.pending == nil {
			p.pending = map[string]chan Volume{}
		}
		p.pending[v.ID] = ch
		return v
	}
}

func statfs(v Volume) Volume {
	var st syscall.Statfs_t
	if syscall.Statfs(v.ID, &st) != nil {
		return v
	}
	unit := uint64(st.Bsize)
	v.Online = true
	v.Total, v.Used, v.Free = st.Blocks*unit, (st.Blocks-st.Bfree)*unit, st.Bavail*unit
	return v
}
