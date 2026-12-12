package backup

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"yesnas/internal/steady"
)

// style is which kind of storage to write to; an empty kind is local, and links says symbolic links can be stored.
type style struct {
	kind  string
	links bool
}

// args is which attributes rsync preserves. Another NAS's time may not be accurate to the nanosecond, and the owner may not match; SMB has no permission bits.
// If attributes don't match, unchanged files would be treated as changed and sent again.
func (h style) args() []string {
	var out []string
	switch h.kind {
	case "":
		return []string{"-a", "--modify-window=-1"}
	case "smb":
		out = []string{"-rt", "--chmod=ugo=rwX", "--modify-window=0"}
	case "mount": // mounted cloud drive: no permission bits, and writing a temp file then renaming would transfer it twice
		return []string{"-rt", "--inplace", "--chmod=ugo=rwX", "--modify-window=1"}
	default:
		out = []string{"-rtp", "--modify-window=0"}
	}
	if h.links {
		out = append(out, "-l")
	}
	return out
}

// move renames. SMB closes a just-written file a bit later, and it can't be renamed before it is closed.
func move(from, to string, how style) (err error) {
	for i := 0; ; i++ {
		if err = os.Rename(from, to); err == nil || how.kind == "" || i == 10 || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(time.Second)
	}
}

// ability is what a network storage supports.
type ability struct{ hard, symlinks bool }

func (a ability) fit(mode string) error {
	if mode == "inc" && !a.hard { // incremental relies on hard links; without them every version would take the full space
		return errors.New("doesn't support incremental backups. Choose mirror or full.")
	}
	return nil
}

// try tries writing and creating a link in dir, then deletes them. Don't wait forever when the server doesn't respond.
func try(dir string) (ability, error) {
	type result struct {
		a   ability
		err error
	}
	done := make(chan result, 1)
	go func() {
		a, err := attempt(dir)
		done <- result{a, err}
	}()
	select {
	case r := <-done:
		return r.a, r.err
	case <-time.After(20 * time.Second):
		return ability{}, errors.New("isn't responding")
	}
}

func attempt(dir string) (a ability, err error) {
	denied := errors.New("has no write permission. Choose another folder or account.")
	if os.MkdirAll(dir, 0o775) != nil {
		return a, denied
	}
	tmp, err := os.MkdirTemp(dir, ".yesnas-test-")
	if err != nil {
		return a, denied
	}
	defer os.RemoveAll(tmp)
	f := filepath.Join(tmp, "a")
	if steady.WriteFile(f, []byte("YesNAS"), 0o664) != nil {
		return a, denied
	}
	if os.Link(f, filepath.Join(tmp, "b")) == nil {
		b, err := steady.ReadFile(filepath.Join(tmp, "b"))
		a.hard = err == nil && string(b) == "YesNAS"
	}
	if os.Symlink("a", filepath.Join(tmp, "c")) == nil {
		to, err := os.Readlink(filepath.Join(tmp, "c"))
		a.symlinks = err == nil && to == "a"
	}
	return a, nil
}
