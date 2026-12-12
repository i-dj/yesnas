package files

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// These folders on the system drive belong to the system and programs, and are not classified by type
var systemDirs = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/opt", "/proc", "/root", "/run", "/sbin", "/snap", "/sys", "/tmp", "/usr", "/var"}

// Same as the classification in api/files.ts on the web page, plus VMs
var kinds = []struct {
	name string
	re   *regexp.Regexp
}{
	{"vm", regexp.MustCompile(`(?i)\.(qcow2?|vmdk|vdi|vhdx?|img|raw)$`)},
	{"image", regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|heic|heif|avif|bmp|tiff?|svg|arw|dng|cr2|nef)$`)},
	{"video", regexp.MustCompile(`(?i)\.(mp4|mov|mkv|avi|webm|m4v|ts|m2ts|wmv|flv)$`)},
	{"audio", regexp.MustCompile(`(?i)\.(mp3|flac|m4a|aac|wav|ogg|opus)$`)},
	{"doc", regexp.MustCompile(`(?i)\.(pdf|docx?|xlsx?|pptx?|key|pages|numbers|md|txt|epub)$`)},
	{"zip", regexp.MustCompile(`(?i)\.(zip|rar|7z|tar|t?gz|xz|zst|iso|dmg)$`)},
}

// TrashName is the trash folder in each storage.
const TrashName = trashName

// Kind classifies by name and size; others are empty.
func Kind(name string, size int64) string { return kindOf(name, size) }

func kindOf(name string, size int64) string {
	for _, k := range kinds {
		// videos and TypeScript code have the same extension, and small ones are code; camera photos are also called raw, and are much smaller than virtual drives
		if !k.re.MatchString(name) || k.name == "video" && size < 1<<20 && strings.HasSuffix(strings.ToLower(name), ".ts") {
			continue
		}
		if k.name == "vm" && size < 256<<20 && strings.HasSuffix(strings.ToLower(name), ".raw") {
			return "image"
		}
		return k.name
	}
	return ""
}

// usage counts how much each kind of file takes on each storage. It counts only when someone is looking, so drives are not kept awake all the time.
type usage struct {
	mu   sync.Mutex
	busy bool
	next time.Time
	last map[string]map[string]int64 // mount location → type → bytes
}

// get returns the last result, and recounts in the background when it expires.
func (u *usage) get(ctx context.Context, roots []string) (map[string]map[string]int64, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	fresh := !slices.ContainsFunc(roots, func(r string) bool { return u.last[r] == nil })
	if !u.busy && len(roots) > 0 && (!fresh || time.Now().After(u.next)) {
		u.busy = true
		go func() {
			start, out := time.Now(), map[string]map[string]int64{}
			for _, r := range roots {
				out[r] = scan(ctx, r)
				u.mu.Lock()
				if ctx.Err() == nil {
					now := map[string]map[string]int64{r: out[r]} // switch to a new one; the one being sent out must not be changed
					for k, v := range u.last {
						if k != r {
							now[k] = v
						}
					}
					u.last = now
				}
				u.mu.Unlock()
			}
			u.mu.Lock()
			defer u.mu.Unlock()
			// the more files, the longer the interval
			u.busy, u.last, u.next = false, out, time.Now().Add(max(10*time.Minute, 60*time.Since(start)))
		}()
	}
	return u.last, u.busy
}

func scan(ctx context.Context, root string) map[string]int64 {
	out := map[string]int64{}
	st, err := os.Stat(root)
	if err != nil {
		return out
	}
	dev := st.Sys().(*syscall.Stat_t).Dev
	seen := map[uint64]bool{} // a hard link counts only once
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			if root == "/" && slices.Contains(systemDirs, p) {
				return fs.SkipDir
			}
			if i, err := d.Info(); err != nil || i.Sys().(*syscall.Stat_t).Dev != dev {
				return fs.SkipDir
			}
			// hidden files and program dependencies all count as other
			if name := d.Name(); name != trashName && (hidden(name) || name == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		i, err := d.Info()
		if err != nil {
			return nil
		}
		sys := i.Sys().(*syscall.Stat_t)
		if sys.Nlink > 1 {
			if seen[sys.Ino] {
				return nil
			}
			seen[sys.Ino] = true
		}
		kind := kindOf(d.Name(), i.Size())
		if strings.Contains(p, "/"+trashName+"/") {
			kind = "trash"
		}
		if kind != "" {
			out[kind] += sys.Blocks * 512 // actual usage; virtual drives are much smaller than they look
		}
		return nil
	})
	return out
}
