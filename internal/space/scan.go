package space

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
	"yesnas/internal/files"
	"yesnas/internal/snaps"
	"yesnas/internal/steady"
)

const (
	depth   = 6       // how many levels of folders to record
	minDupe = 1 << 20 // smaller duplicates would not take much anyway
)

// On the system drive these belong to the system and programs
var systemDirs = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/opt", "/proc", "/root", "/run", "/sbin", "/snap", "/sys", "/tmp", "/usr", "/var"}

// ageDays is the dividing line between new and old files, in days
var ageDays = []int{30, 182, 365, 3 * 365}

// tally is the newly added space: days → type → folder → bytes; an empty folder means the total.
type tally map[int]map[string]map[string]int64

func (t tally) add(w int, kind, dir string, n int64) {
	if t[w] == nil {
		t[w] = map[string]map[string]int64{}
	}
	if t[w][kind] == nil {
		t[w][kind] = map[string]int64{}
	}
	t[w][kind][dir] += n
}

func (t tally) merge(o tally) {
	for w, kinds := range o {
		for k, dirs := range kinds {
			for d, n := range dirs {
				t.add(w, k, d, n)
			}
		}
	}
}

// mainly is the innermost folder that holds most of the content.
func mainly(dirs map[string]int64) (best string) {
	for d, n := range dirs {
		if d != "" && n*10 >= dirs[""]*6 && (len(d) > len(best) || len(d) == len(best) && d < best) {
			best = d
		}
	}
	return best
}

type file struct {
	path string
	size int64
}

type found struct {
	kinds   map[string]int64
	born    tally
	same    map[int64][]file // files of the same size
	partial bool             // there are unreadable folders
	dirs    map[string]*folder
	big     []Item                      // large files
	backups []string                    // folders produced by backups
	months  map[string]map[string]int64 // new space per month over the last 12 months: year-month → type → bytes
	ages    []int64                     // by last modification time: within a month, half a year, a year, three years, older
	clean   map[string]*Group           // files found by rules that can be cleaned
}

// scan looks at all files in one storage. binds are folders that containers write to themselves; duplicate files inside are not the user's business.
func scan(ctx context.Context, root string, now time.Time, binds []string) found {
	out := found{kinds: map[string]int64{}, born: tally{}, same: map[int64][]file{}, dirs: map[string]*folder{}, clean: map[string]*Group{}, months: map[string]map[string]int64{}, ages: make([]int64, len(ageDays)+1)}
	first := time.Date(now.Year(), now.Month()-11, 1, 0, 0, 0, 0, now.Location())
	var top unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, root, 0, unix.STATX_BASIC_STATS, &top) != nil {
		out.partial = true
		return out
	}
	seen := map[uint64]bool{} // a hard link is counted only once
	quiet := ""               // no duplicate search in this folder
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d != nil && p == filepath.Join(root, snaps.Folder) { // snapshots are counted separately
			return fs.SkipDir
		}
		if err != nil {
			out.partial = out.partial || d != nil && d.Name() != "lost+found"
			return nil
		}
		if quiet != "" && !strings.HasPrefix(p, quiet) {
			quiet = ""
		}
		var st unix.Statx_t
		if unix.Statx(unix.AT_FDCWD, p, unix.AT_SYMLINK_NOFOLLOW|unix.AT_STATX_DONT_SYNC, unix.STATX_BASIC_STATS|unix.STATX_BTIME, &st) != nil {
			return nil // just deleted
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			if st.Dev_major != top.Dev_major || st.Dev_minor != top.Dev_minor || root == "/" && slices.Contains(systemDirs, p) {
				return fs.SkipDir
			}
			if quiet == "" {
				saved := backup(p)
				if saved {
					out.backups = append(out.backups, p)
				}
				if saved || strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || slices.Contains(binds, p) {
					quiet = p + "/"
				}
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if st.Nlink > 1 {
			if seen[st.Ino] {
				return nil
			}
			seen[st.Ino] = true
		}
		size, n := int64(st.Size), int64(st.Blocks)*512
		kind := files.Kind(d.Name(), size)
		if trashed(p) {
			kind = "trash"
		} else if kind == "" {
			kind = "file"
		}
		out.kinds[kind] += n
		var up []string
		if kind != "trash" {
			up = parents(root, p)
			for _, dir := range up {
				f := out.dirs[dir]
				if f == nil {
					f = &folder{kinds: map[string]int64{}}
					out.dirs[dir] = f
				}
				f.add(kind, n, st.Mtime.Sec)
			}
			if n >= bigFile {
				out.big = append(out.big, Item{Kind: "file", Path: p, Bytes: n, Mod: date(st.Mtime.Sec), Main: kind})
			}
		}
		if kind != "trash" {
			mod := time.Unix(st.Mtime.Sec, 0)
			at := mod
			if st.Mask&unix.STATX_BTIME != 0 && st.Btime.Sec > 0 {
				at = time.Unix(st.Btime.Sec, 0)
			}
			if !at.Before(first) {
				m := at.In(now.Location()).Format("2006-01")
				if out.months[m] == nil {
					out.months[m] = map[string]int64{}
				}
				out.months[m][kind] += n
			}
			i := 0
			for i < len(ageDays) && now.Sub(mod) > time.Duration(ageDays[i])*day {
				i++
			}
			out.ages[i] += n
		}
		if st.Mask&unix.STATX_BTIME != 0 && kind != "trash" {
			age := now.Sub(time.Unix(st.Btime.Sec, 0))
			for _, w := range windows {
				if age < time.Duration(w)*day {
					out.born.add(w, kind, "", n)
					for _, dir := range up {
						out.born.add(w, kind, dir, n)
					}
				}
			}
		}
		if quiet == "" && kind != "trash" {
			if c := cleanKind(d.Name(), now.Sub(time.Unix(st.Mtime.Sec, 0))); c != "" {
				g := out.clean[c]
				if g == nil {
					g = &Group{Kind: c}
					out.clean[c] = g
				}
				g.Bytes += n
				g.Count++
				g.Items = append(g.Items, Item{Kind: "file", Path: p, Bytes: n, Mod: date(st.Mtime.Sec)})
			}
		}
		if quiet == "" && size >= minDupe && n > 0 && kind != "file" && kind != "trash" && kind != "vm" {
			out.same[size] = append(out.same[size], file{p, size})
		}
		return nil
	})
	return out
}

// backup is a folder produced by backups; the extra copy is on purpose.
func backup(dir string) bool {
	for _, mark := range []string{".yesnas-backup", "state.json.gz"} {
		if _, err := os.Lstat(filepath.Join(dir, mark)); err == nil {
			return true
		}
	}
	return false
}

// parents is the levels of folders p is in, not including root.
func parents(root, p string) []string {
	out := []string{}
	base := strings.TrimSuffix(root, "/") + "/"
	for i := len(base); i < len(p) && len(out) < depth; i++ {
		if p[i] == '/' {
			out = append(out, p[:i])
		}
	}
	return out
}

/* -- duplicate files -- */

type Dupe struct {
	Size  int64    `json:"size"`
	Paths []string `json:"paths"`
}

func (d Dupe) waste() int64 { return d.Size * int64(len(d.Paths)-1) }

func (f found) dupes(ctx context.Context) []Dupe {
	out := []Dupe{}
	for size, list := range f.same {
		if len(list) < 2 {
			continue
		}
		groups, where := map[[32]byte][]string{}, map[uint64]bool{}
		for _, x := range list {
			if ctx.Err() != nil {
				return nil
			}
			got, err := steady.Run(x.path, func() (seen, error) {
				sum, at, err := look(x)
				return seen{sum, at}, err
			})
			sum, at := got.sum, got.at
			if err != nil || at != 0 && where[at] { // a clone, sharing the same data with another
				continue
			}
			where[at] = true
			groups[sum] = append(groups[sum], x.path)
		}
		for _, paths := range groups {
			if len(paths) > 1 {
				slices.Sort(paths)
				out = append(out, Dupe{size, paths})
			}
		}
	}
	return out
}

type seen struct {
	sum [32]byte
	at  uint64
}

// look reads one chunk each from the start, middle and end, plus where the data is on the drive. If the size and all three chunks match, it is taken as a duplicate.
func look(x file) (sum [32]byte, at uint64, err error) {
	f, err := os.Open(x.path)
	if err != nil {
		return sum, 0, err
	}
	defer f.Close()
	const part = 64 << 10
	h, buf := sha256.New(), make([]byte, part)
	for _, off := range []int64{0, x.size / 2, x.size - part} {
		n, err := f.ReadAt(buf, off)
		if err != nil && err != io.EOF {
			return sum, 0, err
		}
		h.Write(buf[:n])
	}
	return [32]byte(h.Sum(nil)), extent(f), nil
}

// extent is where the first chunk of data is on the drive, 0 if it cannot be asked (FIEMAP).
func extent(f *os.File) uint64 {
	var b [32 + 56]byte
	binary.NativeEndian.PutUint64(b[8:], ^uint64(0)) // the whole file
	binary.NativeEndian.PutUint32(b[24:], 1)         // only one extent wanted
	const fiemap = 0xC020660B
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, f.Fd(), fiemap, uintptr(unsafe.Pointer(&b))); e != 0 || binary.NativeEndian.Uint32(b[20:]) == 0 {
		return 0
	}
	return binary.NativeEndian.Uint64(b[32+8:])
}

// logs is the size of the system logs.
func logs() (n int64) {
	_ = filepath.WalkDir("/var/log/journal", func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Sys().(*syscall.Stat_t).Blocks * 512
			}
		}
		return nil
	})
	return n
}

// Group is one kind of cleanable files; Items keeps only the largest.
type Group struct {
	Kind  string `json:"kind"` // installers partial junk
	Bytes int64  `json:"bytes"`
	Count int    `json:"count"`
	Items []Item `json:"items"`
}

var (
	installers = []string{".dmg", ".pkg", ".exe", ".msi", ".deb", ".rpm", ".apk", ".appimage"}
	unfinished = []string{".part", ".crdownload", ".download", ".partial", ".aria2", ".!ut", ".tmp"}
)

// cleanKind judges by file name and how long since it changed: installers left for 3 months, unfinished downloads untouched for 3 days, and junk files left by the system.
func cleanKind(name string, age time.Duration) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case name == ".DS_Store" || name == "Thumbs.db":
		return "junk"
	case slices.Contains(installers, ext) && age > 90*day:
		return "installers"
	case slices.Contains(unfinished, ext) && age > 3*day:
		return "partial"
	}
	return ""
}
