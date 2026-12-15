package files

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"yesnas/internal/shares"
)

// Denied is the reason the signed-in user may not read a folder.
type Denied struct{ error }

// Folder is a folder another part of YesNAS reads for a user. It only gives what that user sees in Files.
type Folder struct {
	Path string
	root *os.Root // links can't lead outside the folder
	skip func(path string) bool
}

// OpenFolder opens a folder to read for the signed-in user, by the same rule as Files. The caller closes it.
func (s *Service) OpenFolder(ctx context.Context, path string) (*Folder, error) {
	path, err := absolute(path)
	if err != nil {
		return nil, err
	}
	if err := s.check(ctx, path, false); err != nil {
		return nil, Denied{err}
	}
	if inSystemHome(path) {
		return nil, Denied{errors.New("You don't have access to this location. Ask an admin to grant it")}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, plain(err)
	}
	sys, foreign := s.systemDirs(), s.skipper(ctx)
	return &Folder{Path: path, root: root, skip: func(p string) bool {
		return slices.Contains(sys, p) || path == "/" && slices.Contains(systemDirs, p) || foreign != nil && foreign(p)
	}}, nil
}

// Walk calls each for every file in the folder and its subfolders, with its path inside the folder. Links, hidden files and
// what Files doesn't list are left out. unread counts the subfolders that couldn't be opened.
func (f *Folder) Walk(ctx context.Context, each func(name string, size int64)) (unread int, err error) {
	err = fs.WalkDir(f.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if p == "." {
				return plain(err)
			}
			unread++
			return nil // WalkDir doesn't go into a folder it can't list
		}
		if p == "." {
			return nil
		}
		if d.IsDir() {
			if hidden(d.Name()) || f.skip(filepath.Join(f.Path, p)) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || hidden(d.Name()) || slices.Contains(shares.Decoys, d.Name()) {
			return nil
		}
		if i, err := d.Info(); err == nil {
			each(p, i.Size())
		}
		return nil
	})
	return unread, err
}

// Open opens a file found by Walk. One that was replaced by a link since then is refused.
func (f *Folder) Open(name string) (*os.File, fs.FileInfo, error) {
	was, err := f.root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !was.Mode().IsRegular() {
		return nil, nil, errors.New("not a regular file")
	}
	file, err := f.root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	st, err := file.Stat()
	if err == nil && !os.SameFile(was, st) {
		err = errors.New("the file changed while it was being opened")
	}
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, st, nil
}

func (f *Folder) Close() error { return f.root.Close() }
