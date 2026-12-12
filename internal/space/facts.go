package space

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"yesnas/internal/files"
)

const (
	bigDir      = 100 << 20
	bigFile     = 200 << 20
	mostDirs    = 160
	mostRest    = 40
	mostFolders = 400
	mostFiles   = 100
	mostUsed    = 8 // big files in use, only to give the AI an idea
)

// Item is something taking up space. The AI can only pick from these; sizes and locations follow what is here.
type Item struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"` // dir file dupes builds images trash snaps logs
	Path  string   `json:"path,omitempty"`
	Paths []string `json:"paths,omitempty"` // duplicate files
	Bytes int64    `json:"bytes"`           // how much can be freed after cleanup
	Files int      `json:"files,omitempty"`
	Mod   string   `json:"mod,omitempty"`  // date of the latest modification inside
	Main  string   `json:"main,omitempty"` // mainly which kind of files
	Used  bool     `json:"used,omitempty"` // in use by a program, cannot be cleaned
}

// folder is all the content of a folder, including the levels below.
type folder struct {
	bytes int64
	files int
	mod   int64
	kinds map[string]int64
}

func (f *folder) add(kind string, n, mod int64) {
	f.bytes += n
	f.files++
	f.mod = max(f.mod, mod)
	f.kinds[kind] += n
}

func (f *folder) main() (best string) {
	for k, n := range f.kinds {
		if n > f.kinds[best] || n == f.kinds[best] && k < best {
			best = k
		}
	}
	return best
}

func date(sec int64) string { return time.Unix(sec, 0).Format(time.DateOnly) }

func within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// When touches is true, p is inside a folder in use, or contains one in use.
func touches(p string, used []string) bool {
	return slices.ContainsFunc(used, func(u string) bool { return within(p, u) || within(u, p) })
}

// pick selects the large ones from all folders. Those whose content is almost all in one subfolder are not listed; those in use list only the outermost level.
func pick(dirs map[string]*folder, used []string) []Item {
	only := map[string]bool{}
	for p, f := range dirs {
		if up := dirs[filepath.Dir(p)]; up != nil && f.bytes*20 >= up.bytes*19 {
			only[filepath.Dir(p)] = true
		}
	}
	out := []Item{}
	for p, f := range dirs {
		if f.bytes < bigDir || only[p] && !slices.Contains(used, p) {
			continue
		}
		if slices.ContainsFunc(used, func(u string) bool { return p != u && within(p, u) }) {
			continue
		}
		out = append(out, Item{Kind: "dir", Path: p, Bytes: f.bytes, Files: f.files, Mod: date(f.mod), Main: f.main(), Used: touches(p, used)})
	}
	return largest(out, mostDirs)
}

func largest(list []Item, most int) []Item {
	slices.SortFunc(list, func(a, b Item) int {
		if a.Bytes != b.Bytes {
			return cmp.Compare(b.Bytes, a.Bytes)
		}
		return strings.Compare(a.Path, b.Path)
	})
	return list[:min(len(list), most)]
}

// systemCaches is the caches, temporary files and logs left by programs on the system drive; unreadable ones do not count.
func systemCaches(ctx context.Context) (out []Item) {
	for _, top := range []string{"/var/cache", "/var/crash", "/var/log", "/var/tmp", "/tmp"} {
		list, _ := filepath.Glob(top + "/*")
		for _, p := range list {
			if p == "/var/log/journal" { // counted separately
				continue
			}
			f := folder{kinds: map[string]int64{}}
			_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err != nil || !d.Type().IsRegular() {
					return nil
				}
				if i, err := d.Info(); err == nil {
					f.add("file", i.Sys().(*syscall.Stat_t).Blocks*512, i.ModTime().Unix())
				}
				return nil
			})
			if f.bytes >= bigDir/2 {
				out = append(out, Item{Kind: "dir", Path: p, Bytes: f.bytes, Files: f.files, Mod: date(f.mod)})
			}
		}
	}
	return out
}

// label numbers each item.
func label(list []Item) []Item {
	for i := range list {
		list[i].ID = fmt.Sprintf("%c%d", list[i].Kind[0], i+1)
	}
	return list
}

// swaps is the swap files the system is using.
func swaps() (out []string) {
	b, _ := os.ReadFile("/proc/swaps")
	for _, l := range strings.Split(string(b), "\n") {
		if p := strings.Fields(l); len(p) > 1 && p[1] == "file" {
			out = append(out, p[0])
		}
	}
	return out
}

func trashed(p string) bool { return strings.Contains(p, "/"+files.TrashName+"/") }

// Latest returns the result from within the last hour; if older, it recounts first.
func (s *Service) Latest(ctx context.Context) (*Report, error) {
	for wait := time.Duration(0); ; wait = 2 * time.Second {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		s.mu.Lock()
		r, busy := s.last, s.busy
		s.mu.Unlock()
		if busy {
			continue
		}
		if s.age() <= fresh {
			return r, nil
		}
		if s.refresh(ctx); s.age() > fresh && !s.working() {
			return nil, errors.New("Storage usage analysis hasn't finished")
		}
	}
}

func (s *Service) working() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy
}

// Now is the current size of one kind of cleanable content.
func (s *Service) Now(kind string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil {
		for _, x := range s.last.Items {
			if x.Kind == kind {
				return x.Bytes
			}
		}
	}
	return 0
}

// folders is the folders for people to click open level by level; ones that are too small are not listed.
func folders(dirs map[string]*folder, used []string) []Item {
	out := []Item{}
	for p, f := range dirs {
		if f.bytes >= 256<<20 {
			out = append(out, Item{Kind: "dir", Path: p, Bytes: f.bytes, Files: f.files, Mod: date(f.mod), Main: f.main(), Used: touches(p, used)})
		}
	}
	return largest(out, mostFolders)
}
