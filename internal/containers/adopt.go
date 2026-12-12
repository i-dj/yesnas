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
	"strings"
)

// keeper is the container holding this project's Compose file: Arcane, Portainer and the like store the file in their own data directory.
func (s *Service) keeper(p Project) (Container, bool) {
	if p.File == "" || strings.Contains(p.File, ",") {
		return Container{}, false
	}
	// many apps have a directory like /app/data, so look only at those that can manage Docker
	list := *s.current.Load()
	i := slices.IndexFunc(list, func(c Container) bool {
		return c.Project != p.Name && slices.ContainsFunc(c.Mounts, func(m Mount) bool { return strings.HasSuffix(m.Source, "/docker.sock") }) &&
			slices.ContainsFunc(c.Mounts, func(m Mount) bool { return m.Target != "/" && within(m.Target, p.File) })
	})
	if i < 0 {
		return Container{}, false
	}
	return list[i], true
}

// copyOut reads a file out of a container.
func (d *Docker) copyOut(ctx context.Context, id, path string) ([]byte, error) {
	body, err := d.do(ctx, http.MethodGet, "/containers/"+id+"/archive", url.Values{"path": {path}})
	if err != nil {
		return nil, err
	}
	defer body.Close()
	t := tar.NewReader(body)
	if h, err := t.Next(); err != nil || h.Typeflag != tar.TypeReg || h.Size > maxYAML {
		return nil, errors.New("Couldn't read " + path)
	}
	return io.ReadAll(t)
}

// adopt takes over a project built by another tool: take out its files into the project directory, then deploy with the same config.
func (s *Service) adopt(ctx context.Context, name string) error {
	old, err := s.project(name)
	if err != nil {
		return err
	}
	c, ok := s.keeper(old)
	if old.Reason == "" || name == self || !ok || !validProject.MatchString(name) {
		return errors.New("Couldn't find its Compose file")
	}
	yaml, err := s.docker.copyOut(ctx, c.ID, old.File)
	if err != nil {
		return err
	}
	p := Project{Name: name, Dir: filepath.Join(s.place(), name)}
	p.File = filepath.Join(p.Dir, "compose.yaml")
	for _, f := range []string{p.File, filepath.Join(p.Dir, ".env")} {
		if _, err := os.Lstat(f); err == nil {
			return errors.New(f + " already exists")
		}
	}
	if err := os.MkdirAll(p.Dir, 0o755); err != nil {
		return err
	}
	env := filepath.Join(p.Dir, ".env")
	if b, err := s.docker.copyOut(ctx, c.ID, filepath.Join(old.Dir, ".env")); err == nil {
		if err := os.WriteFile(env, b, 0o600); err != nil {
			return err
		}
	}
	undo := func() {
		_ = os.Remove(env)
		_ = os.Remove(p.Dir) // won't delete if there is something else inside
	}
	res, dirs := s.checkIn(ctx, p, string(yaml))
	if res.Error != "" {
		undo()
		return errors.New(res.Error)
	}
	if slices.ContainsFunc(dirs, func(d string) bool { return within(p.Dir, d) }) {
		undo()
		return fmt.Errorf("Its data uses relative paths, which would break after moving. Change them in %s.", c.Name)
	}
	if err := s.deployTo(p, nil, string(yaml), res, dirs, false); err != nil {
		undo()
		return err
	}
	return nil
}
