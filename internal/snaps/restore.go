package snaps

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"yesnas/internal/sys"
)

// top written in Dirs stands for the top level of the storage pool: for clone it is everything, for restore it is the files not in any folder.
const top = "."

// systemDir is the folder where the USB-stick system keeps itself, and it is running: it must not be touched when restoring a storage pool.
const systemDir = ".yesnas"

// safeDir checks a relative path in the storage pool: no level may be a link, otherwise it would write outside.
func safeDir(root, dir string) error {
	if !filepath.IsLocal(dir) || filepath.Clean(dir) != dir || dir == "." || strings.HasPrefix(dir, ".") {
		return errors.New("Invalid folder: " + dir)
	}
	at := root
	for seg := range strings.SplitSeq(dir, "/") {
		at = filepath.Join(at, seg)
		i, err := os.Lstat(at)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !i.IsDir() {
			return errors.New(at + " isn't a folder")
		}
	}
	return nil
}

// restore runs in the background after the checks; mu must be taken first.
func (m *Manager) restore(ctx context.Context, root string, d *meta, s Snap, r Request) error {
	from := filepath.Join(root, Folder, s.ID)
	switch r.Kind {
	case "pool":
		r.Dirs = nil
	case "files":
		if len(r.Dirs) == 0 {
			return errors.New("Choose files")
		}
		if len(r.Drop) != 0 && len(r.Drop) != len(r.Dirs) {
			return errors.New("Invalid request")
		}
		// files that only exist after the snapshot cannot be restored; skip
		var dirs, drop []string
		for i, x := range r.Dirs {
			gone := ""
			if len(r.Drop) > 0 && r.Drop[i] != "" {
				gone = r.Drop[i]
				if err := safeFile(root, gone); err != nil {
					return err
				}
			}
			if err := errors.Join(safeFile(root, x), safeFile(from, x)); err != nil {
				return err
			}
			if i, err := os.Lstat(filepath.Join(from, x)); err == nil && i.Mode().IsRegular() {
				dirs, drop = append(dirs, x), append(drop, gone)
			}
		}
		if len(dirs) == 0 {
			return errors.New("This snapshot doesn't contain these files")
		}
		r.Dirs, r.Drop = dirs, drop
	case "dirs", "clone":
		if len(r.Dirs) == 0 || r.Kind == "clone" && len(r.Dirs) != 1 {
			return errors.New("Choose a folder")
		}
		for _, x := range r.Dirs {
			if x == top {
				continue
			}
			if err := errors.Join(safeDir(root, x), safeDir(from, x)); err != nil {
				return err
			}
			if i, err := os.Lstat(filepath.Join(from, x)); err != nil || !i.IsDir() {
				return fmt.Errorf("This snapshot doesn't contain %s", x)
			}
			// a separate subvolume is not in the snapshot, only an empty folder is: restoring from it would delete all current content
			if sub, err := subvolume(root, x); err != nil || sub {
				return fmt.Errorf("%s is a separate subvolume. This snapshot doesn't contain its content, so it can't be restored.", x)
			}
		}
	default:
		return errors.New("Invalid restore method")
	}
	what := "Restore"
	to := ""
	if r.Kind == "clone" {
		what = "Clone"
		name := strings.TrimSpace(r.Name)
		if name == "" || len(name) > 120 || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:*?\"<>|%#;\x00\n") {
			return errors.New("Invalid folder name")
		}
		to = filepath.Join(root, name)
		if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("A folder named %s already exists", name)
		}
	} else if r.PreSnap {
		if err := take(ctx, root, d, Snap{Name: "Before restore " + sys.Now().Format("01-02 15:04"), Auto: true}); err != nil {
			return err
		}
	}
	if r.Kind != "clone" {
		d.Pending = true
		if err := save(root, *d); err != nil {
			return err
		}
	}
	m.halt(r.Pool)
	j := &job{what: what}
	m.jobs[r.Pool] = j
	delete(m.errs, r.Pool)
	step := func(p float64) {
		m.mu.Lock()
		j.pct = p
		m.mu.Unlock()
	}
	go func() {
		ctx := context.Background() // stopping halfway is worse
		var err error
		switch r.Kind {
		case "clone":
			if err = sys.Run(ctx, "cp", "-a", "--reflink=always", "--", filepath.Join(from, r.Dirs[0]), to); err == nil && r.Dirs[0] == top {
				err = tidy(to)
			}
			if err != nil {
				_ = os.RemoveAll(to) // just created, not original data
			}
		case "pool":
			err = mirror(ctx, from, root, step)
		case "files":
			done := 0
			for i, x := range r.Dirs {
				to := filepath.Join(root, x)
				// check again before starting: the path may have been replaced by a link after the check
				if err = safeFile(root, x); err == nil {
					err = parents(root, from, filepath.Dir(x))
				}
				if err == nil {
					// --remove-destination: when the target is a link, replace the link instead of writing through it to elsewhere
					err = sys.Run(ctx, "cp", "-a", "--reflink=auto", "--remove-destination", "--", filepath.Join(from, x), to)
				}
				if err != nil {
					break
				}
				done = i + 1
				step(float64(i+1) * 100 / float64(len(r.Dirs)))
			}
			for i, x := range r.Drop {
				if i >= done || x == "" {
					continue
				}
				if f, e := os.Lstat(filepath.Join(root, x)); e == nil && f.Mode().IsRegular() {
					_ = os.Remove(filepath.Join(root, x))
				}
			}
		default:
			for i, x := range r.Dirs {
				part := func(p float64) { step((float64(i)*100 + p) / float64(len(r.Dirs))) }
				if x == top {
					err = putBack(ctx, from, root, part)
				} else if err = safeDir(root, x); err == nil { // check again before starting
					err = mirror(ctx, filepath.Join(from, x), filepath.Join(root, x), part)
				}
				if err != nil {
					break
				}
			}
		}
		slog.Info("snapshot "+r.Kind, "pool", root, "snap", s.ID, "dirs", r.Dirs, "err", err)
		m.mu.Lock()
		defer m.mu.Unlock()
		j.done = true
		if d, e := load(root); e == nil && err == nil && r.Kind != "clone" {
			d.Pending = false
			err = save(root, d)
		}
		if err != nil {
			m.errs[r.Pool] = fmt.Sprintf("%s failed: %s", what, err)
		}
	}()
	return nil
}

var percent = regexp.MustCompile(`\s(\d+)%`)

// mirror makes to identical to from, leaving unchanged files alone; the to folder itself is not replaced, so containers and shares using it are unaffected.
// modify-window=-1 compares times to the nanosecond, otherwise files changed within the same second with the same size would be taken as unchanged.
func mirror(ctx context.Context, from, to string, step func(float64)) error {
	args := []string{"-aHAX", "--modify-window=-1", "--numeric-ids", "--delete", "--no-inc-recursive", "--info=progress2", "--outbuf=L", "--exclude=/" + Folder, "--exclude=/" + systemDir}
	if _, err := os.Stat(to); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(to, 0o755); err != nil {
			return err
		}
	}
	other, err := foreign(ctx, to)
	if err != nil {
		return err
	}
	for _, x := range other {
		args = append(args, "--exclude=/"+escape(x))
	}
	return rsync(ctx, args, "", from, to, step)
}

// loose is the files at the top level that are not in any folder, not including hidden ones.
func loose(dir string) (out []string, err error) {
	list, err := os.ReadDir(dir)
	for _, e := range list {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out, err
}

// putBack puts the top-level files back; ones added since are not deleted, and folders are left alone.
func putBack(ctx context.Context, from, to string, step func(float64)) error {
	names, err := loose(from)
	if err != nil || len(names) == 0 {
		return err
	}
	// prefix with / (rsync strips it), otherwise names starting with # and ; are taken as comments
	args := []string{"-aHAX", "--modify-window=-1", "--numeric-ids", "--info=progress2", "--outbuf=L", "--from0", "--files-from=-"}
	return rsync(ctx, args, "/"+strings.Join(names, "\x00/")+"\x00", from, to, step)
}

// tidy removes from the clone what only makes sense for the original storage pool: snapshot records, recycle bin, unfinished uploads.
func tidy(dir string) error {
	list, err := os.ReadDir(dir)
	for _, e := range list {
		if n := e.Name(); n == Folder || n == systemDir || n == ".recycle" || strings.HasPrefix(n, ".yesnas-") {
			err = errors.Join(err, os.RemoveAll(filepath.Join(dir, n)))
		}
	}
	return err
}

func rsync(ctx context.Context, args []string, in, from, to string, step func(float64)) error {
	cmd := exec.CommandContext(ctx, "rsync", append(args, "--", from+"/", to+"/")...)
	cmd.Stdin = strings.NewReader(in)
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	var fail bytes.Buffer
	cmd.Stderr = &fail
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("rsync isn't installed")
	}
	lines := bufio.NewScanner(out)
	lines.Split(sys.SplitProgress)
	for lines.Scan() {
		if x := percent.FindStringSubmatch(lines.Text()); x != nil {
			p, _ := strconv.ParseFloat(x[1], 64)
			step(p)
		}
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 24 {
		return nil
	}
	if err != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(fail.String()), "\n")
		return errors.New(first)
	}
	return nil
}

// foreign finds the subvolumes and other mount points in dir. Snapshots do not contain their content, so they must be skipped when restoring, otherwise they would be emptied.
func foreign(ctx context.Context, dir string) (out []string, err error) {
	b, err := exec.CommandContext(ctx, "find", dir, "-xdev", "-type", "d", "-printf", `%D\0%P\0`).Output()
	if err != nil {
		return nil, errors.New("Couldn't read all of the existing folder, so nothing was restored")
	}
	f := strings.Split(string(b), "\x00")
	for i := 2; i+1 < len(f); i += 2 {
		if f[i] != f[0] && f[i+1] != Folder && !strings.HasPrefix(f[i+1], Folder+"/") {
			out = append(out, f[i+1])
		}
	}
	return out, nil
}

// subvolume says dir in the storage pool is a separate subvolume (not on the same device number as the storage pool).
func subvolume(root, dir string) (bool, error) {
	var top, at syscall.Stat_t
	if err := syscall.Lstat(root, &top); err != nil {
		return false, err
	}
	if err := syscall.Lstat(filepath.Join(root, dir), &at); err != nil {
		return false, nil //nolint:nilerr // already deleted; recreate it from the snapshot
	}
	return at.Dev != top.Dev, nil
}

// parents creates the folders the restored files go in: missing folders are created with the owner and permissions from the snapshot, otherwise they would be root's and others could not write.
func parents(root, from, dir string) error {
	if dir == "." {
		return nil
	}
	at, src := root, from
	for seg := range strings.SplitSeq(dir, "/") {
		at, src = filepath.Join(at, seg), filepath.Join(src, seg)
		if _, err := os.Lstat(at); err == nil {
			continue
		}
		i, err := os.Lstat(src)
		if err != nil || !i.IsDir() {
			return fmt.Errorf("The snapshot doesn't contain the folder %s", src)
		}
		if err := os.Mkdir(at, i.Mode().Perm()); err != nil {
			return err
		}
		st := i.Sys().(*syscall.Stat_t)
		if err := errors.Join(os.Lchown(at, int(st.Uid), int(st.Gid)), os.Chmod(at, i.Mode().Perm())); err != nil {
			return err
		}
	}
	return nil
}

// escape handles special characters in rsync rules; without wildcards a backslash is an ordinary character.
func escape(s string) string {
	if !strings.ContainsAny(s, "*?[") {
		return s
	}
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(s)
}

// safeFile checks the relative path of a file in the storage pool: no level above may be a link, and it must not be a link or folder itself.
func safeFile(root, p string) error {
	if !filepath.IsLocal(p) || filepath.Clean(p) != p || strings.HasPrefix(p, Folder+"/") {
		return errors.New("Invalid file: " + p)
	}
	if d := filepath.Dir(p); d != "." {
		if err := safeDir(root, d); err != nil {
			return err
		}
	}
	if i, err := os.Lstat(filepath.Join(root, p)); err == nil && !i.Mode().IsRegular() {
		return errors.New(p + " isn't a file")
	}
	return nil
}
