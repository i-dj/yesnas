package containers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"yesnas/internal/events"
	slow "yesnas/internal/steady"
)

// When changing the storage directory, move the existing apps along. One at a time: stop -> copy -> start at the new location -> delete the original only after it runs normally.
// If any step fails, restart with the original files.

// Movable is an app folder in the storage directory.
type Movable struct {
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"` // why it can't be moved

	dir     string
	single  *Container // standalone container
	project *Project
}

// Moving is what is being moved, used for recovery if the program restarts midway.
type Moving struct {
	From string   `json:"from"`
	To   string   `json:"to"`
	Up   []string `json:"up"` // containers that were running
}

const moveTimeout = 24 * time.Hour

func uses(c Container, dir string) bool {
	return slices.ContainsFunc(c.Mounts, func(m Mount) bool { return m.Type == "bind" && within(dir, m.Source) })
}

// movables lists what can be moved when switching to to.
func (s *Service) movables(to string, all []Container, projects []Project) []Movable {
	out := []Movable{}
	for _, place := range s.places() {
		if place == to {
			continue
		}
		list, _ := os.ReadDir(place)
		for _, e := range list {
			dir := filepath.Join(place, e.Name())
			if !e.IsDir() || !validName.MatchString(e.Name()) {
				continue
			}
			m := Movable{Name: e.Name(), dir: dir}
			m.Reason = s.plan(&m, to, all, projects)
			if m.Reason == "" && slices.ContainsFunc(out, func(x Movable) bool { return x.Name == m.Name && x.Reason == "" }) {
				m.Reason = "There are two folders with the same name"
			}
			out = append(out, m)
		}
	}
	return out
}

func (s *Service) plan(m *Movable, to string, all []Container, projects []Project) string {
	if !s.ownDir(m.dir, true) {
		return "Other storage is mounted inside it"
	}
	if slices.ContainsFunc(append(s.places(), to), func(p string) bool { return within(m.dir, p) }) {
		return "The new folder is inside it"
	}
	if list, err := os.ReadDir(filepath.Join(to, m.Name)); !os.IsNotExist(err) && (err != nil || len(list) > 0) {
		return "The new folder already has a folder with the same name"
	}
	for _, p := range projects {
		if p.Dir == m.dir {
			if p.Reason != "" {
				return p.Reason
			}
			if filepath.Dir(p.File) != m.dir {
				return "Its Compose file is somewhere else"
			}
			m.project = &p
		}
	}
	for _, c := range all {
		if !uses(c, m.dir) || m.project != nil && c.Project == m.project.Name {
			continue
		}
		if c.Project != "" || m.project != nil || m.single != nil {
			return c.Name + " also uses it"
		}
		m.single = &c
	}
	return ""
}

// shift replaces the path in dir with the one in to.
func shift(path, dir, to string) string {
	if within(dir, path) {
		return to + strings.TrimPrefix(path, dir)
	}
	return path
}

// rebind switches the mounted folders in the container config to the new location.
func rebind(conf object, dir, to string) {
	host := conf["HostConfig"].(object)
	binds := []string{}
	for _, b := range texts2(host["Binds"]) {
		src, rest, _ := strings.Cut(b, ":")
		binds = append(binds, shift(src, dir, to)+":"+rest)
	}
	var mounts []any
	list, _ := host["Mounts"].([]any)
	for _, x := range list {
		if m, ok := x.(object); ok && m["Type"] == "bind" {
			n := object{}
			for k, v := range m {
				n[k] = v
			}
			src, _ := m["Source"].(string)
			n["Source"], x = shift(src, dir, to), n
		}
		mounts = append(mounts, x)
	}
	host["Binds"], host["Mounts"] = binds, mounts
}

// retext replaces absolute paths written in text with the new ones; /a/app2 does not count as inside /a/app.
func retext(text, dir, to string) string {
	var b strings.Builder
	for {
		i := strings.Index(text, dir)
		if i < 0 {
			return b.String() + text
		}
		end := i + len(dir)
		whole := end == len(text) || strings.ContainsRune("/:\"' \t\r\n,#}]", rune(text[end]))
		b.WriteString(text[:i])
		if whole {
			b.WriteString(to)
		} else {
			b.WriteString(dir)
		}
		text = text[end:]
	}
}

// migrate moves in the background and records it in the log when done.
func (s *Service) migrate(to string, list []Movable) {
	step, end := s.tasks.BeginProgress(source, "Move apps", fmt.Sprintf("%d apps to %s", len(list), to))
	go func() {
		defer s.moving.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), moveTimeout)
		defer cancel()
		var errs []error
		for i, m := range list {
			step(float64(i) * 100 / float64(len(list)))
			if err := s.moveOne(ctx, m, filepath.Join(to, m.Name)); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", m.Name, err))
				s.rec.Record(events.Error, source, fmt.Sprintf("Couldn't move %s: %s", m.Name, err))
			} else {
				s.rec.Record(events.OK, source, fmt.Sprintf("Moved %s to %s", m.Name, to))
			}
			s.reload(ctx)
		}
		end(errors.Join(errs...))
	}()
}

func (s *Service) moveOne(ctx context.Context, m Movable, to string) (err error) {
	if !s.beginDeploy(m.Name) {
		return errors.New("Deployment in progress. Try again later.")
	}
	defer func() { s.endDeploy(m.Name, err) }()
	s.line(m.Name, "Moving to "+to, "dim", 0)
	if offline(to) {
		return errors.New("The storage for the new folder isn't mounted")
	}
	// things may have changed while queued
	all, err := s.docker.List(ctx)
	if err != nil {
		return err
	}
	now := Movable{Name: m.Name, dir: m.dir}
	if why := s.plan(&now, filepath.Dir(to), all, s.projects()); why != "" {
		return errors.New(why)
	}
	m = now
	job := Moving{From: m.dir, To: to, Up: []string{}}
	var members []Container
	for _, c := range all {
		if m.project != nil && c.Project == m.project.Name || m.single != nil && c.ID == m.single.ID {
			members = append(members, c)
			if c.Running() {
				job.Up = append(job.Up, c.ID)
			}
		}
	}
	var conf *details
	var before []string
	if m.single != nil {
		if err := s.dependents(ctx, *m.single); err != nil {
			return err
		}
		if conf, err = s.docker.inspect(ctx, m.single.ID); err != nil {
			return err
		}
		if auto, _ := conf.raw.HostConfig["AutoRemove"].(bool); auto {
			return errors.New("This container is deleted automatically when it stops (--rm), so it can't be moved")
		}
	}
	if m.project != nil && len(members) > 0 {
		yaml, err := slow.ReadFile(m.project.File)
		if err != nil {
			return err
		}
		res, dirs := s.checkIn(ctx, *m.project, string(yaml))
		if res.Error != "" {
			return errors.New(res.Error)
		}
		before = dirs
	}

	if err := s.changePrefs(ctx, func(p *Prefs) { p.Moving = &job }); err != nil {
		return err
	}
	finish := func() { // note it first, then delete; if restarted halfway through deleting, it won't be taken as not fully moved
		_ = s.changePrefs(context.WithoutCancel(ctx), func(p *Prefs) { p.Moving = nil })
	}
	defer finish()
	replaced := false // the new one has already been tried; the original is switched back by swap or compose
	err = func() error {
		for _, id := range job.Up {
			if err := s.docker.Act(ctx, id, "stop"); err != nil {
				return err
			}
		}
		s.line(m.Name, "Copying…", "dim", 10)
		if err := s.copyDir(ctx, m.dir, to); err != nil {
			return err
		}
		if list, err := s.docker.List(ctx); err != nil {
			return err
		} else if slices.ContainsFunc(list, func(c Container) bool { return c.Running() && uses(c, m.dir) }) {
			return errors.New("The app was started during copying. Try again.")
		}
		s.line(m.Name, "Starting from the new location…", "dim", 85)
		switch {
		case m.project != nil:
			return s.moveProject(ctx, *m.project, to, members, before, &replaced)
		case m.single != nil:
			s.editing.Lock()
			defer s.editing.Unlock()
			spec := conf.spec()
			rebind(spec, m.dir, to)
			replaced = true
			return s.docker.swap(ctx, conf, m.single.Name, spec, m.single.Running(), true)
		}
		return nil
	}()
	ctx = context.WithoutCancel(ctx)
	if err != nil {
		if !replaced {
			err = errors.Join(err, s.startAll(ctx, job.Up))
		}
		s.discard(ctx, to)
		return err
	}
	finish()
	if e := s.discard(ctx, m.dir); e != nil {
		s.line(m.Name, "Couldn't delete the original folder: "+e.Error(), "err", 0)
		s.rec.Record(events.Warn, source, fmt.Sprintf("%s was moved, but the original %s couldn't be deleted: %s", m.Name, m.dir, e))
	}
	return nil
}

func (s *Service) startAll(ctx context.Context, ids []string) error {
	var errs []error
	for _, id := range ids {
		if err := s.docker.Act(ctx, id, "start"); err != nil {
			errs = append(errs, fmt.Errorf("Couldn't restart the original: %w", err))
		}
	}
	return errors.Join(errs...)
}

// discard deletes the copy that isn't wanted; it isn't deleted if a container still uses it.
func (s *Service) discard(ctx context.Context, dir string) error {
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return nil
	}
	list, err := s.docker.List(ctx)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(list, func(c Container) bool { return uses(c, dir) || c.Dir == dir }); i >= 0 {
		return errors.New(list[i].Name + " is still using it")
	}
	if !s.ownDir(dir, true) {
		return errors.New("Other storage is mounted inside it")
	}
	return s.wipe(ctx, dir)
}

// moveProject redeploys with the copied files; if it fails to start, use the original.
func (s *Service) moveProject(ctx context.Context, p Project, to string, members []Container, before []string, replaced *bool) error {
	next := Project{Name: p.Name, Dir: to, File: shift(p.File, p.Dir, to)}
	for _, f := range []string{next.File, filepath.Join(to, ".env")} {
		b, err := slow.ReadFile(f)
		if os.IsNotExist(err) && f != next.File {
			continue
		}
		if err != nil {
			return errors.New("Couldn't read " + f)
		}
		if text := retext(string(b), p.Dir, to); text != string(b) {
			st, err := os.Stat(f)
			if err != nil {
				return err
			}
			if err := slow.WriteFile(f, []byte(text), st.Mode().Perm()); err != nil {
				return err
			}
		}
	}
	if len(members) == 0 {
		return nil
	}
	yaml, err := slow.ReadFile(next.File)
	if err != nil {
		return err
	}
	res, after := s.checkIn(ctx, next, string(yaml))
	if res.Error != "" {
		return errors.New(res.Error)
	}
	want := []string{}
	for _, d := range before {
		want = append(want, shift(d, p.Dir, to))
	}
	slices.Sort(want)
	slices.Sort(after)
	if !slices.Equal(want, after) {
		return errors.New("It uses relative paths to folders outside it, which would break after moving")
	}
	up, idle := map[string]bool{}, []string{}
	for _, c := range members {
		if c.Running() {
			up[c.service] = true
		}
	}
	for _, svc := range res.Services {
		if !up[svc] {
			idle = append(idle, svc)
		}
	}
	run := func(p Project) error {
		args := []string{"up", "--detach", "--force-recreate"}
		if len(up) == 0 {
			args = []string{"up", "--no-start", "--force-recreate"}
		}
		if err := s.follow(compose(ctx, p, p.File, args...), p.Name, 2*len(res.Services)+1); err != nil {
			return err
		}
		bad, err := s.await(ctx, func(c Container) bool { return c.Project == p.Name && up[c.service] })
		if err == nil && len(bad) > 0 {
			t, _ := s.diagnose(ctx, bad[0].ID)
			err = fmt.Errorf("%s couldn't start: %s", bad[0].Name, t.text())
		}
		if err == nil && len(up) > 0 && len(idle) > 0 { // ones that were stopped stay stopped
			_ = compose(ctx, p, p.File, append([]string{"stop"}, idle...)...).Run()
		}
		return err
	}
	*replaced = true
	if err := run(next); err != nil {
		s.line(p.Name, err.Error(), "err", 0)
		s.line(p.Name, "Moving back to the original location…", "dim", 0)
		ctx = context.WithoutCancel(ctx)
		if e := run(p); e != nil {
			return fmt.Errorf("%w. Moving back to the original location also failed: %w", err, e)
		}
		return fmt.Errorf("%w. Moved back to the original location.", err)
	}
	return nil
}

// copyAsRoot copies including owner and permissions; many files belong to a user inside the container and can't be read by ourselves.
func (s *Service) copyAsRoot(ctx context.Context, from, to string) error {
	binds := object{"Binds": []string{from + ":/from:ro", filepath.Dir(to) + ":/to"}}
	out, err := s.helper(ctx, binds, "du", "-sk", "/from")
	if err != nil {
		return errors.New("Couldn't read " + from)
	}
	n, _, _ := strings.Cut(strings.TrimSpace(out), "\t")
	kb, err := strconv.ParseUint(n, 10, 64)
	if err != nil {
		return fmt.Errorf("Couldn't read the size of %s", from)
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(filepath.Dir(to), &st); err != nil {
		return err
	}
	if free := st.Bavail * uint64(st.Bsize); kb*1024+kb*1024/20 > free {
		return fmt.Errorf("Not enough space: needs %.1f GB, only %.1f GB left", float64(kb)*1024/1e9, float64(free)/1e9)
	}
	_ = os.Remove(to) // empty folder with the same name
	out, err = s.helper(ctx, binds, "cp", "-a", "/from", "/to/"+filepath.Base(to))
	if err != nil {
		return errors.New("Copying didn't finish: " + cmp.Or(lastLine(out), err.Error()))
	}
	return nil
}

// recover tidies up what wasn't fully moved at program start: restart the original apps and remove half-copied ones.
func (s *Service) recover(ctx context.Context) {
	job := s.prefs.Load().Moving
	if job == nil {
		return
	}
	err := s.startAll(ctx, job.Up)
	if _, e := os.Stat(job.From); e == nil {
		if e := s.discard(ctx, job.To); e != nil {
			slog.Warn("discard half moved app", "dir", job.To, "err", e)
		}
	}
	if e := s.changePrefs(ctx, func(p *Prefs) { p.Moving = nil }); e != nil {
		slog.Warn("clear moving", "err", e)
	}
	msg, level := fmt.Sprintf("YesNAS restarted while moving %s, so it wasn't moved", filepath.Base(job.From)), events.Warn
	if err != nil {
		msg, level = fmt.Sprintf("YesNAS restarted while moving %s, so it wasn't moved. %s", filepath.Base(job.From), err), events.Error
	}
	s.rec.Record(level, source, msg)
}
