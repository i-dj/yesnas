package containers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"

	"yesnas/internal/admin"
	"yesnas/internal/auth"
	"yesnas/internal/events"
	"yesnas/internal/i18n"
	"yesnas/internal/storage"
	"yesnas/internal/sys"
)

const (
	prefsKey  = "containers"
	pruneTime = "03:30"
)

type Mirror struct {
	URL string `json:"url"`
	On  bool   `json:"on"`
}

// Prefs is the part of the container service settings that this program carries out; Docker's own settings are in daemon.json.
type Prefs struct {
	Off        []string          `json:"off"` // disabled mirror addresses; enabled ones are in daemon.json
	Prune      bool              `json:"prune"`
	PruneEvery string            `json:"pruneEvery"`       // daily weekly monthly
	Auto       []string          `json:"auto"`             // containers and projects with auto-update
	Dir        string            `json:"dir"`              // new apps go here; empty means the default
	Past       []string          `json:"past,omitempty"`   // used before
	Failed     map[string]string `json:"failed,omitempty"` // ones that failed to start after auto-update: image -> ID
	Moving     *Moving           `json:"moving,omitempty"`
	Shift      *string           `json:"shift,omitempty"` // the folder Docker's own data is being moved to
}

type prefsView struct {
	Prefs
	Daemon admin.Daemon          `json:"daemon"`
	Setup  string                `json:"setup"` // command that must run first
	Apps   string                `json:"apps"`  // where new apps actually go
	Root   string                `json:"root"`  // data directory
	Lost   string                `json:"lost"`  // data directory that can't be found
	Driver string                `json:"driver"`
	Cgroup string                `json:"cgroup"`
	Shift  *admin.EngineProgress `json:"shift,omitempty"` // how far moving Docker's data is
}

func (s *Service) view(ctx context.Context, r *http.Request) (any, error) {
	v := prefsView{Prefs: *s.prefs.Load(), Apps: s.place()}
	b, err := os.ReadFile(admin.DaemonFile)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if v.Daemon, err = admin.ReadDaemon(b); err != nil {
		return nil, errors.New(admin.DaemonFile + " has an invalid format")
	}
	if !storage.HelperReady(ctx) {
		v.Setup = storage.SetupCommand()
	}
	v.Lost = s.lost()
	if now := s.shifting.Load(); now != nil {
		p := *now
		p.Step, v.Shift = i18n.R(r, p.Step), &p
	}
	var info struct{ DockerRootDir, Driver, CgroupVersion string }
	// when the directory is missing or being moved Docker isn't running; the page still opens so it can be set again
	if err := s.docker.get(ctx, "/info", nil, &info); err != nil && v.Lost == "" && v.Shift == nil {
		return nil, err
	}
	v.Root, v.Driver, v.Cgroup = info.DockerRootDir, info.Driver, info.CgroupVersion
	return v, nil
}

func (s *Service) prefsRoutes(mux *http.ServeMux) {
	s.handle(mux, "GET /api/v1/docker/settings", func(ctx context.Context, r *http.Request) (any, error) { return s.view(ctx, r) })
	s.handle(mux, "POST /api/v1/docker/settings", func(ctx context.Context, r *http.Request) (any, error) {
		p, err := read[Prefs](r)
		if err != nil {
			return nil, err
		}
		if !slices.Contains([]string{"daily", "weekly", "monthly"}, p.PruneEvery) {
			return nil, errors.New("Invalid settings")
		}
		if err := s.changePrefs(ctx, func(now *Prefs) { now.Off, now.Prune, now.PruneEvery = p.Off, p.Prune, p.PruneEvery }); err != nil {
			return nil, err
		}
		s.rec.Record(events.Info, source, "Changed Docker settings")
		return s.view(ctx, r)
	})
	// when switching to this directory, which apps can be moved along
	s.handle(mux, "POST /api/v1/docker/place/apps", func(ctx context.Context, r *http.Request) (any, error) {
		q, err := read[struct{ Dir string }](r)
		if err != nil {
			return nil, err
		}
		dir, err := s.resolve(q.Dir)
		if err != nil {
			return nil, err
		}
		all, err := s.docker.List(ctx)
		if err != nil {
			return nil, err
		}
		list := s.movables(cmp.Or(dir, s.base()), all, s.projects())
		for i := range list {
			list[i].Reason = i18n.R(r, list[i].Reason)
		}
		return list, nil
	})
	s.handle(mux, "POST /api/v1/docker/place", func(ctx context.Context, r *http.Request) (any, error) {
		if !auth.IsAdmin(ctx) { // Docker's own settings and folder reach the whole system
			return nil, errors.New("Only admins can do this")
		}
		q, err := read[struct {
			Dir  string
			Move []string // apps moved along
		}](r)
		if err != nil {
			return nil, err
		}
		if !s.moving.TryLock() {
			return nil, errors.New("Apps are being moved. Wait for it to finish.")
		}
		busy := false
		defer func() {
			if !busy {
				s.moving.Unlock()
			}
		}()
		dir, err := s.choose(q.Dir)
		if err != nil {
			return nil, err
		}
		var list []Movable
		to := cmp.Or(dir, s.base())
		if len(q.Move) > 0 {
			if err := os.MkdirAll(to, 0o755); err != nil {
				return nil, errors.New("You don't have permission to write to " + to)
			}
			all, err := s.docker.List(ctx)
			if err != nil {
				return nil, err
			}
			list = slices.DeleteFunc(s.movables(to, all, s.projects()), func(m Movable) bool { return m.Reason != "" || !slices.Contains(q.Move, m.Name) })
		}
		if s.lost() != "" { // the data is gone, so Docker starts over
			if err := setEngine(ctx, dir); err != nil {
				return nil, err
			}
		} else if dir != s.prefs.Load().Dir {
			if !storage.HelperReady(ctx) {
				return nil, errors.New("The system helper needs an update: " + storage.SetupCommand())
			}
			if s.selfInside(ctx) {
				return nil, errors.New("Can't change this for now: YesNAS's own database is in a Docker volume, and it can't run while Docker is moved.")
			}
			then := s.moving.Unlock
			if len(list) > 0 {
				then = func() { s.migrate(to, list) }
			}
			if err := s.shift(ctx, dir, then); err != nil {
				return nil, err
			}
			busy = true
			return s.view(ctx, r)
		}
		if err := s.placed(ctx, dir); err != nil {
			return nil, err
		}
		if len(list) > 0 {
			busy = true
			s.migrate(to, list)
		}
		return s.view(ctx, r)
	})
	s.handle(mux, "POST /api/v1/docker/daemon", func(ctx context.Context, r *http.Request) (any, error) {
		if !auth.IsAdmin(ctx) { // Docker's own settings and folder reach the whole system
			return nil, errors.New("Only admins can do this")
		}
		d, err := read[admin.Daemon](r)
		if err != nil {
			return nil, err
		}
		d.LiveRestore = true // always on, see keepLive
		if !storage.HelperReady(ctx) {
			return nil, errors.New("The system helper needs an update: " + storage.SetupCommand())
		}
		body, err := json.Marshal(admin.Request{Docker: &d})
		if err != nil {
			return nil, err
		}
		// after Docker restarts, containers that don't start automatically must be restored too
		var up []Container
		for _, c := range *s.current.Load() {
			if c.Running() {
				up = append(up, c)
			}
		}
		if _, err := storage.CallHelper(ctx, "system/docker", body); err != nil {
			return nil, err
		}
		for _, c := range up {
			if err := s.docker.Act(ctx, c.ID, "start"); err != nil {
				slog.Warn("start after docker restart", "name", c.Name, "err", err)
			}
		}
		s.rec.Record(events.Info, source, "Changed Docker settings")
		return s.view(ctx, r)
	})
	s.handle(mux, "POST /api/v1/docker/mirror-test", func(ctx context.Context, r *http.Request) (any, error) {
		in, err := read[struct{ URL string }](r)
		if err != nil {
			return nil, err
		}
		u, err := url.Parse(in.URL)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" {
			return nil, errors.New("Invalid address")
		}
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.JoinPath("/v2/").String(), nil)
		if err != nil {
			return nil, err
		}
		start := time.Now()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, errors.New("Couldn't connect")
		}
		_, _ = io.CopyN(io.Discard, res.Body, 1<<10)
		_ = res.Body.Close()
		// the image registry answers 200, or 401 asking for login
		if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusUnauthorized {
			return nil, fmt.Errorf("The server returned %d. It isn't a usable registry.", res.StatusCode)
		}
		return map[string]int64{"ms": time.Since(start).Milliseconds()}, nil
	})
}

// tend checks every minute whether it is time to clean up or update.
// keepLive keeps containers running when Docker restarts or upgrades (live-restore). A home NAS doesn't use Swarm, so leaving it on does no harm,
// so there is no switch; if it is off at startup, turn it on; this item takes effect on reload, and containers aren't interrupted.
func (s *Service) keepLive(ctx context.Context) {
	b, err := os.ReadFile(admin.DaemonFile)
	if err != nil && !os.IsNotExist(err) {
		return
	}
	d, err := admin.ReadDaemon(b)
	if err != nil || d.LiveRestore || !storage.HelperReady(ctx) {
		return
	}
	d.LiveRestore = true
	body, err := json.Marshal(admin.Request{Docker: &d})
	if err != nil {
		return
	}
	if _, err := storage.CallHelper(ctx, "system/docker", body); err != nil {
		slog.Warn("turn on live-restore", "err", err)
		return
	}
	slog.Info("turned on docker live-restore")
}

func (s *Service) tend(ctx context.Context) {
	s.keepLive(ctx)
	s.watchEngine(ctx)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now, p := sys.Now(), *s.prefs.Load()
		at := now.Format("15:04")
		if at == last {
			continue
		}
		last = at
		s.watchEngine(ctx)
		if p.Prune && at == pruneTime && (p.PruneEvery == "daily" || p.PruneEvery == "weekly" && now.Weekday() == time.Sunday || p.PruneEvery == "monthly" && now.Day() == 1) {
			if _, err := s.pruneImages(ctx); err != nil {
				slog.Warn("prune images", "err", err)
			}
		}
		if at == updateTime && len(p.Auto) > 0 {
			go s.updateAll(ctx)
		}
	}
}
