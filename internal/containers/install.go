package containers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"yesnas/internal/events"
)

// App is a single container installed from the store, needing no Compose.
type App struct {
	Form
	User string   `json:"user"`
	Shm  uint64   `json:"shm"` // shared memory, in bytes
	Cmd  []string `json:"cmd"`
}

// Named finds a container by name.
func (s *Service) Named(name string) (Container, bool) {
	list := s.current.Load()
	if list == nil {
		return Container{}, false
	}
	i := slices.IndexFunc(*list, func(c Container) bool { return c.Name == name })
	if i < 0 {
		return Container{}, false
	}
	return (*list)[i], true
}

// Install installs a single container.
func (s *Service) Install(a App) error { return s.install(a) }

// Folder is where a new app goes.
func (s *Service) Folder() string { return s.place() }

// install checks first, then in the background pulls the image, creates the container and waits for it to run stably; progress uses the same topic as Compose deployment.
func (s *Service) install(a App) error {
	if err := a.check(); err != nil {
		return err
	}
	list := *s.current.Load()
	if slices.ContainsFunc(list, func(c Container) bool { return c.Name == a.Name }) || slices.ContainsFunc(s.projects(), func(p Project) bool { return p.Name == a.Name }) {
		return fmt.Errorf("The name %s is already in use", a.Name)
	}
	busy := listening()
	for _, p := range a.Ports {
		for _, c := range list {
			if slices.ContainsFunc(c.Ports, func(x Port) bool { return x.Host == p.Host && x.Proto == p.Proto }) {
				return fmt.Errorf("Port %d is already used by %s", p.Host, c.Name)
			}
		}
		if busy[fmt.Sprintf("%d/%s", p.Host, p.Proto)] {
			return fmt.Errorf("Port %d is already used by another program on the system", p.Host)
		}
	}
	if !s.beginDeploy(a.Name) {
		return errors.New(a.Name + " is already being installed")
	}
	step, end := s.tasks.BeginProgress(source, "Install "+a.Name, a.Image)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), deployTimeout)
		defer cancel()
		err := s.setup(ctx, a, func(pct float64) {
			step(pct)
			s.progress(a.Name, int(pct))
		})
		s.endDeploy(a.Name, err)
		end(err)
		if err != nil {
			s.rec.Record(events.Error, source, fmt.Sprintf("Couldn't install %s: %s", a.Name, err))
		} else {
			s.rec.Record(events.OK, source, "Installed "+a.Name)
		}
		s.reload(ctx)
	}()
	return nil
}

func (s *Service) setup(ctx context.Context, a App, step func(pct float64)) error {
	for _, m := range a.Mounts {
		if strings.HasPrefix(m.Source, "/") {
			if err := s.makeDir(ctx, m.Source); err != nil {
				return err
			}
		}
	}
	s.line(a.Name, "$ docker pull "+a.Image, "dim", 0)
	err := s.docker.Pull(ctx, a.Image, func(pct float64) { step(pct * 0.9) }, func(l string) { s.line(a.Name, l, "dim", 0) })
	if err != nil {
		if _, e := s.docker.imageID(ctx, a.Image); e != nil {
			return err
		}
	}
	id, err := s.docker.create(ctx, a.Name, a.spec())
	if err != nil {
		return err
	}
	if err := s.docker.Act(ctx, id, "start"); err != nil {
		_ = s.docker.remove(ctx, id)
		return err
	}
	s.line(a.Name, "Waiting for the service to stabilize…", "dim", 95)
	step(95)
	bad, err := s.await(ctx, func(c Container) bool { return c.ID == id })
	if err == nil && len(bad) > 0 { // keep the container; the reason is visible in the details
		t, _ := s.diagnose(ctx, id)
		err = errors.New(t.text())
	}
	return err
}

// spec is the create request for the app.
func (a App) spec() object {
	a.Network = "bridge"
	host := object{}
	conf := object{"HostConfig": host, "NetworkingConfig": object{}}
	a.apply(conf, Form{Restart: "no"})
	if a.User != "" {
		conf["User"] = a.User
	}
	if len(a.Cmd) > 0 {
		conf["Cmd"] = a.Cmd
	}
	if a.Shm > 0 {
		host["ShmSize"] = a.Shm
	}
	return conf
}

func (s *Service) progress(name string, pct int) {
	s.deploying.Lock()
	defer s.deploying.Unlock()
	d := s.deploys[name]
	if pct <= d.Pct {
		return
	}
	d.Pct = pct
	s.deploys[name] = d
	s.pub.Publish(topicDeploys, maps.Clone(s.deploys))
}
