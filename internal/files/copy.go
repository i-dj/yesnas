package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"yesnas/internal/events"
	"yesnas/internal/steady"
)

const tmpName = ".yesnas-copy-"

// within means path is dir itself or inside it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// paste copies or moves paths into dir, adding a number on name conflicts. Pure renames finish immediately; those that need to copy content go to the background, with later set to true.
func (s *Service) paste(ctx context.Context, paths []string, dir string, move bool) (later bool, err error) {
	title, into, failed := "Copy %s", "Can't copy a folder into itself", "Couldn't copy %s: %s"
	if move {
		title, into, failed = "Move %s", "Can't move a folder into itself", "Couldn't move %s: %s"
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false, plain(err)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return false, errors.New("The destination isn't a folder")
	}
	if !writable(dir) {
		return false, fmt.Errorf("You don't have permission to write to \"%s\"", filepath.Base(dir))
	}
	// check everything first, rather than finding out halfway that it cannot be done
	for _, p := range paths {
		st, err := os.Lstat(p)
		if err != nil {
			return false, plain(err)
		}
		if from, err := filepath.EvalSymlinks(p); err == nil && st.IsDir() && within(real, from) {
			return false, errors.New(into)
		}
		if move {
			if err := s.movable(p); err != nil {
				return false, err
			}
		}
	}
	var rest []string
	for _, p := range paths {
		if !move {
			rest = append(rest, p)
			continue
		}
		if filepath.Dir(p) == dir { // already here
			continue
		}
		to := vacant(filepath.Join(dir, filepath.Base(p)))
		switch err := os.Rename(p, to); {
		case err == nil:
			s.follow(ctx, p, to)
		case errors.Is(err, syscall.EXDEV): // on another storage; can only copy over and then delete
			rest = append(rest, p)
		default:
			return false, plain(err)
		}
	}
	if len(rest) == 0 {
		return false, nil
	}
	name := filepath.Base(rest[0])
	if len(rest) > 1 {
		name = fmt.Sprintf("%[2]d items, including %[1]s", name, len(rest))
	}
	// a copy leaves out what the caller can't see; a move can't hold others' personal folders (see movable)
	var skip func(string) bool
	if !move {
		skip = s.skipper(ctx)
	}
	step, gate, end := s.jobs.BeginGate(source, fmt.Sprintf(title, name), fmt.Sprintf("To %s", dir))
	if distant(dir) {
		gate.Sends()
	}
	done := make(chan error, 1)
	go func() {
		err := s.transfer(rest, dir, move, skip, func(pct float64) {
			step(pct)
			gate.Wait(context.Background())
		})
		end(err)
		if err != nil {
			s.rec.Record(events.Error, source, fmt.Sprintf(failed, name, err.Error()))
		}
		done <- err
	}()
	// wait for small files to finish, so they show up on the page right away
	select {
	case err := <-done:
		return false, err
	case <-time.After(1500 * time.Millisecond):
		return true, nil
	}
}

// distant means dir is on another device: SMB, NFS or a cloud drive.
func distant(dir string) bool {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return false
	}
	return slices.Contains([]uint32{unix.SMB2_SUPER_MAGIC, unix.CIFS_SUPER_MAGIC, unix.NFS_SUPER_MAGIC, unix.FUSE_SUPER_MAGIC}, uint32(st.Type))
}

func (s *Service) transfer(paths []string, dir string, move bool, skip func(string) bool, step func(float64)) error {
	var total, got int64
	for _, p := range paths {
		n, err := weigh(p, skip)
		if err != nil {
			return err
		}
		total += n
	}
	if uint64(total) > free(dir) {
		return errors.New("Not enough space")
	}
	last := time.Now()
	add := func(n int) {
		got += int64(n)
		if total > 0 && time.Since(last) > time.Second {
			last = time.Now()
			step(min(99, float64(got)/float64(total)*100))
		}
	}
	for _, p := range paths {
		tmp := filepath.Join(dir, tmpName+newID())
		to := ""
		s.copying(tmp, true)
		err := clone(p, tmp, skip, add)
		if err == nil && move {
			err = flush(dir)
		}
		if err == nil {
			to = vacant(filepath.Join(dir, filepath.Base(p)))
			err = plain(os.Rename(tmp, to))
		}
		if err != nil {
			_ = removeAll(tmp)
		}
		s.copying(tmp, false)
		if err != nil {
			return err
		}
		if !move {
			continue
		}
		// delete the original only once it has fully arrived at the new location
		if err := removeAll(p); err != nil {
			return fmt.Errorf("Copied to the new location, but couldn't delete the original \"%s\": %s", filepath.Base(p), err.Error())
		}
		s.follow(context.Background(), p, to)
	}
	return nil
}

// weigh is the number of bytes to copy; folders skip says yes to are left out.
func weigh(path string, skip func(string) bool) (n int64, err error) {
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("Couldn't read \"%s\": %s", filepath.Base(p), plain(err).Error())
		}
		if d.IsDir() && p != path && skip != nil && skip(p) {
			return fs.SkipDir
		}
		if i, err := d.Info(); err == nil && i.Mode().IsRegular() {
			n += i.Size()
		}
		return nil
	})
	return n, err
}

// clone copies a file or a whole folder, keeping permissions and modification times; links are copied as links. If any item cannot be read, the whole thing fails.
// Folders inside that skip says yes to are left out.
func clone(from, to string, skip func(string) bool, add func(int)) error {
	st, err := os.Lstat(from)
	if err != nil {
		return plain(err)
	}
	bad := func(err error) error {
		if err == nil {
			return nil
		}
		return fmt.Errorf("\"%s\": %s", filepath.Base(from), plain(err).Error())
	}
	switch {
	case st.Mode()&os.ModeSymlink != 0:
		dst, err := os.Readlink(from)
		if err == nil {
			err = os.Symlink(dst, to)
		}
		return bad(err)
	case st.IsDir():
		if err := os.Mkdir(to, 0o700); err != nil {
			return bad(err)
		}
		list, err := os.ReadDir(from)
		if err != nil {
			return bad(err)
		}
		for _, d := range list {
			p := filepath.Join(from, d.Name())
			if d.IsDir() && skip != nil && skip(p) {
				continue
			}
			if err := clone(p, filepath.Join(to, d.Name()), skip, add); err != nil {
				return err
			}
		}
	case st.Mode().IsRegular():
		if err := copyFile(from, to, add); err != nil {
			return bad(err)
		}
	default:
		return fmt.Errorf("\"%s\" isn't a regular file and can't be copied", filepath.Base(from))
	}
	// exFAT and others do not support permissions; failing to change them is not a failure
	_ = os.Chmod(to, st.Mode().Perm())
	_ = os.Chtimes(to, time.Time{}, st.ModTime())
	return nil
}

func copyFile(from, to string, add func(int)) error {
	in, err := steady.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := steady.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	// copy piece by piece so progress can be reported; on the same storage the file system shares the data directly
	for {
		n, e := io.CopyN(out, in, 16<<20)
		add(int(n))
		if e == io.EOF {
			break
		}
		if e != nil {
			out.Close()
			return e
		}
	}
	return out.Close()
}

// flush waits until the data on this storage is really written to the drive.
func flush(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return plain(err)
	}
	defer f.Close()
	return plain(unix.Syncfs(int(f.Fd())))
}

// copying records the temporary items being written, so they can be cleaned up on the next start if the program exits midway.
func (s *Service) copying(tmp string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.doc.Copying = slices.DeleteFunc(s.doc.Copying, func(p string) bool { return p == tmp })
	if on {
		s.doc.Copying = append(s.doc.Copying, tmp)
	}
	s.save(context.Background())
}

// sweep cleans up what was not finished copying last time; if its storage is not mounted yet, it is left for next time.
func (s *Service) sweep(list []string) {
	for _, p := range list {
		if strings.HasPrefix(filepath.Base(p), tmpName) && exists(p) && removeAll(p) == nil {
			s.copying(p, false)
		}
	}
}
