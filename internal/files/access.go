package files

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

var (
	ErrPath     = errors.New("Invalid path")
	ErrNoFolder = errors.New("The folder doesn't exist")
)

// Access is what a user may do in a folder.
type Access struct {
	Read  bool   `json:"read"`
	Write bool   `json:"write"`
	Path  string `json:"path"` // with links resolved
	// folders inside that Files doesn't show here, such as the one holding everyone's personal folders. Never nil
	Skip []string `json:"skip"`
	// why the folder can't be moved somewhere else, such as a whole storage or a shared folder; empty when it can
	Fixed string `json:"fixed,omitempty"`
}

// AccessTo tells what the user in ctx may do in a folder, by the same rules as Files. It only looks at the folder itself.
func (s *Service) AccessTo(ctx context.Context, path string) (Access, error) {
	out := Access{Skip: []string{}}
	path, err := absolute(path)
	if err != nil {
		return out, ErrPath
	}
	real, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrPermission) {
		out.Path = path // even YesNAS can't get there
		return out, nil
	}
	if err != nil || !isDir(real) {
		return out, ErrNoFolder
	}
	out.Path = real
	if neverListed(path) || neverListed(real) || s.check(ctx, path, false) != nil || s.check(ctx, real, false) != nil {
		return out, nil
	}
	// admins may open every path, but Files still can't list what YesNAS's own account can't read
	const list, change = 4 | 1, 2 | 1 // R_OK|X_OK, W_OK|X_OK
	if syscall.Access(real, list) != nil {
		return out, nil
	}
	out.Read = true
	out.Write = s.check(ctx, path, true) == nil && s.check(ctx, real, true) == nil && syscall.Access(real, change) == nil
	if err := s.movable(real); err != nil {
		out.Fixed = err.Error()
	} else if mounted(real) {
		out.Fixed = fmt.Sprintf("Can't move or delete %s", filepath.Base(real))
	}
	hide := s.systemDirs()
	if real == "/" {
		hide = append(hide, systemDirs...)
	}
	for _, d := range hide {
		if d == "" {
			continue
		}
		if d, err := filepath.EvalSymlinks(d); err == nil && d != real && strings.HasPrefix(d, strings.TrimSuffix(real, "/")+"/") && !slices.Contains(out.Skip, d) {
			out.Skip = append(out.Skip, d)
		}
	}
	return out, nil
}

// mounted says a drive or network storage is mounted at the path.
func mounted(path string) bool {
	list, _ := os.ReadFile("/proc/self/mountinfo")
	for line := range strings.Lines(string(list)) {
		if f := strings.Fields(line); len(f) > 4 && strings.NewReplacer(`\040`, " ", `\011`, "\t", `\134`, `\`).Replace(f[4]) == path {
			return true
		}
	}
	return false
}

// neverListed says the path is in a folder Files leaves out even when showing hidden files: the trash and the saved system.
func neverListed(path string) bool {
	return inSystemHome(path) || slices.ContainsFunc(strings.Split(path, "/"), func(n string) bool { return n == trashName || n == "lost+found" })
}
