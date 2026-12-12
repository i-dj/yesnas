package containers

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	sizeFresh   = 5 * time.Minute
	sizeTimeout = 2 * time.Minute
)

type sized struct {
	n  int64
	at time.Time
}

// Sizes is the space used by mounts, in bytes; ones that can't be read aren't in Each.
type Sizes struct {
	Total int64            `json:"total"`
	Each  map[string]int64 `json:"each"` // by source
}

var (
	duLine = regexp.MustCompile(`^(\d+)\s+/x(\d+)$`)
	system = regexp.MustCompile(`^/$|^/(proc|sys|dev|run|boot|etc|usr|lib|var/run)(/|$)`)
)

// sizes measures a container's mounts; the result is kept for a few minutes so large directories needn't be recomputed every time.
func (s *Service) sizes(ctx context.Context, c Container) Sizes {
	s.measuring.Lock()
	defer s.measuring.Unlock()
	ctx, cancel := context.WithTimeout(ctx, sizeTimeout)
	defer cancel()
	out := Sizes{Each: map[string]int64{}}
	var hidden []Mount // ones we have no permission to read
	for _, m := range c.Mounts {
		if m.Type != "volume" && (m.Type != "bind" || system.MatchString(m.Source)) {
			continue
		}
		if _, err := os.Stat(m.Source); m.Type == "bind" && errors.Is(err, fs.ErrNotExist) { // one already deleted would make the du below fail entirely
			continue
		}
		if had, ok := s.measured[m.Source]; ok && time.Since(had.at) < sizeFresh {
			out.Each[m.Source] = had.n
		} else if n, ok := usedBy(ctx, m.Source); ok && m.Type == "bind" {
			out.Each[m.Source] = n
			s.measured[m.Source] = sized{n, time.Now()}
		} else if !slices.ContainsFunc(hidden, func(x Mount) bool { return x.Source == m.Source }) {
			hidden = append(hidden, m)
		}
	}
	if len(hidden) > 0 && ctx.Err() == nil {
		cmd, mounts := []string{"du", "-sxk"}, []object{}
		for i, m := range hidden {
			at := "/x" + strconv.Itoa(i)
			cmd = append(cmd, at)
			mounts = append(mounts, object{"Type": m.Type, "Source": m.Source, "Target": at, "ReadOnly": true})
		}
		text, _ := s.helper(ctx, object{"Mounts": mounts}, cmd...) // some files vanishing midway also cause errors; having a result is enough
		for _, l := range strings.Split(text, "\n") {
			if w := duLine.FindStringSubmatch(strings.TrimSpace(l)); w != nil {
				kb, _ := strconv.ParseInt(w[1], 10, 64)
				if i, _ := strconv.Atoi(w[2]); i < len(hidden) {
					out.Each[hidden[i].Source] = kb << 10
					s.measured[hidden[i].Source] = sized{kb << 10, time.Now()}
				}
			}
		}
	}
	for a, n := range out.Each { // don't count twice when a parent directory is mounted
		inner := false
		for b := range out.Each {
			inner = inner || a != b && within(b, a)
		}
		if !inner {
			out.Total += n
		}
	}
	return out
}

// binds measures the host directories mounted by all containers.
func (s *Service) binds(ctx context.Context) Sizes {
	var all Container
	for _, c := range *s.current.Load() {
		for _, m := range c.Mounts {
			if m.Type == "bind" {
				all.Mounts = append(all.Mounts, m)
			}
		}
	}
	return s.sizes(ctx, all)
}

// usedBy is the space a folder actually uses, not crossing file systems; anything unreadable counts as failure.
func usedBy(ctx context.Context, root string) (n int64, ok bool) {
	var dev uint64
	seen := map[uint64]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		st, is := info.Sys().(*syscall.Stat_t)
		if !is {
			return nil
		}
		if path == root {
			dev = st.Dev
		} else if st.Dev != dev {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && st.Nlink > 1 { // a hard link is counted once
			if seen[st.Ino] {
				return nil
			}
			seen[st.Ino] = true
		}
		n += st.Blocks * 512
		return nil
	})
	return n, err == nil
}
