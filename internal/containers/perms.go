package containers

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"yesnas/internal/events"
)

// owner is the container's run user; a gid of -1 means unknown and the group is not changed.
type owner struct{ uid, gid int }

func (o owner) String() string {
	if o.gid < 0 {
		return strconv.Itoa(o.uid)
	}
	return fmt.Sprintf("%d:%d", o.uid, o.gid)
}

// runsAs parses the container's User; when it is a name, look up the ID in the container's passwd.
func runsAs(user string, passwd func() (string, error)) (owner, error) {
	name, group, _ := strings.Cut(user, ":")
	o := owner{0, -1}
	if g, err := strconv.ParseUint(group, 10, 31); err == nil {
		o.gid = int(g)
	}
	if u, err := strconv.ParseUint(name, 10, 31); err == nil {
		o.uid = int(u)
		return o, nil
	}
	if name == "" || name == "root" {
		return o, nil
	}
	text, err := passwd()
	if err != nil {
		return o, err
	}
	for _, l := range strings.Split(text, "\n") {
		if f := strings.Split(l, ":"); len(f) > 3 && f[0] == name {
			u, err := strconv.ParseUint(f[2], 10, 31)
			g, err2 := strconv.ParseUint(f[3], 10, 31)
			if err != nil || err2 != nil {
				break
			}
			if o.uid = int(u); o.gid < 0 {
				o.gid = int(g)
			}
			return o, nil
		}
	}
	return o, errors.New("Couldn't find user " + name)
}

// passwd reads the user list in the container; works even if it isn't running.
func (d *Docker) passwd(ctx context.Context, id string) (string, error) {
	body, err := d.do(ctx, http.MethodGet, "/containers/"+id+"/archive", url.Values{"path": {"/etc/passwd"}})
	if err != nil {
		return "", err
	}
	defer body.Close()
	t := tar.NewReader(body)
	if _, err := t.Next(); err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(t, 1<<20))
	return string(b), err
}

// allows judges by Linux's rules: owner, same group, others, looking only at the first that matches.
func allows(st os.FileInfo, o owner) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return true
	}
	need, mode := os.FileMode(6), st.Mode().Perm()
	if st.IsDir() {
		need = 7
	}
	switch {
	case int(sys.Uid) == o.uid:
		mode >>= 6
	case int(sys.Gid) == o.gid:
		mode >>= 3
	}
	return mode&need == need
}

// blocked says dir has content this user can't read or write; when there is a lot, only the first part is looked at.
func blocked(dir string, o owner) bool {
	n, bad := 0, false
	_ = filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if n++; n > 2000 {
			return filepath.SkipAll
		}
		if err != nil { // if even we can't enter, the previous step has already judged by its permissions
			return filepath.SkipDir
		}
		if st, err := e.Info(); err == nil && (st.IsDir() || st.Mode().IsRegular()) && !allows(st, o) {
			// the app deliberately makes its own files read-only
			if sys, ok := st.Sys().(*syscall.Stat_t); path == dir || !ok || int(sys.Uid) != o.uid {
				bad = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	return bad
}

// private says dir is c's own data: inside the same-named folder under the app directory, with no links on the path and no other app using it.
// Photos, videos and the like in a storage pool are not under the app directory and never count.
func (s *Service) private(c Container, dir string) bool {
	i := slices.IndexFunc(s.places(), func(p string) bool { return strings.HasPrefix(dir, p+"/") })
	if i < 0 || filepath.Clean(dir) != dir {
		return false
	}
	place := s.places()[i]
	app, rest, _ := strings.Cut(strings.TrimPrefix(dir, place+"/"), "/")
	if rest == "" || app != c.Name && app != c.Project || !s.ownDir(filepath.Join(place, app), true) {
		return false
	}
	if real, err := filepath.EvalSymlinks(dir); err != nil || real != dir {
		return false
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return false
	}
	return !slices.ContainsFunc(*s.current.Load(), func(x Container) bool {
		return x.ID != c.ID && slices.ContainsFunc(x.Mounts, func(m Mount) bool {
			return m.Type == "bind" && m.Source != "/" && (within(dir, m.Source) || within(m.Source, dir))
		})
	})
}

// perms finds folders that can't be read or written because of wrong ownership and adds them to t.
func (s *Service) perms(ctx context.Context, id, user string, t *Trouble) {
	c, err := s.find(id)
	if err != nil || c.Project == self {
		return
	}
	o, err := runsAs(user, func() (string, error) { return s.docker.passwd(ctx, id) })
	if err != nil || o.uid == 0 { // root switches user itself after starting, so who it is can't be known; don't guess
		return
	}
	outside := false
	for _, m := range c.Mounts {
		if m.Type != "bind" || m.RO || !blocked(m.Source, o) {
			continue
		}
		if s.private(c, m.Source) {
			t.Dirs = append(t.Dirs, m.Source)
		} else {
			outside = true
		}
	}
	t.owner = o
	switch {
	case len(t.Dirs) > 0:
		t.Reason = "No permission to read or write its own data folder"
	case !outside:
		t.Reason = "No permission to write to a folder inside the container, most likely because it runs as the wrong user. If it's from the App Center, try deleting and reinstalling it."
	}
}

// fixPerms gives the diagnosed folders to the container's run user, then restarts it.
func (s *Service) fixPerms(ctx context.Context, c Container, dirs []string) error {
	s.editing.Lock()
	defer s.editing.Unlock()
	t, err := s.diagnose(ctx, c.ID)
	if err != nil {
		return err
	}
	if len(dirs) == 0 || !slices.Equal(dirs, t.Dirs) {
		return errors.New("Something changed. Reopen this container and try again.")
	}
	for _, d := range t.Dirs {
		// -h doesn't follow links
		if err := s.asRoot(ctx, d, "chown", "-hR", t.owner.String(), "/x"); err != nil {
			return err
		}
	}
	s.rec.Record(events.OK, source, fmt.Sprintf("Fixed the folder permissions of %s and restarted it", c.Name))
	return s.docker.Act(ctx, c.ID, "restart")
}
