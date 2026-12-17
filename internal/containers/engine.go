package containers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"yesnas/internal/admin"
	"yesnas/internal/events"
	"yesnas/internal/storage"
)

// dataDir is where Docker's own data (images, containers, volumes) lives: .engine under the directory the user chose,
// or empty if none was chosen, using the system default location.
func (s *Service) dataDir() string {
	if s.prefs.Load().Dir == "" {
		return ""
	}
	return filepath.Join(s.place(), ".engine")
}

// lost is a data directory that can't be found: the storage pool isn't mounted or was deleted.
func (s *Service) lost() string {
	e := s.dataDir()
	if e == "" {
		return ""
	}
	if _, err := os.Stat(filepath.Join(e, admin.EngineMarker)); err != nil {
		return e
	}
	return ""
}

// selfInside means YesNAS's own database sits in a Docker volume: YesNAS would stop in the middle of moving Docker.
func (s *Service) selfInside(ctx context.Context) bool {
	var c struct {
		State  struct{ Running bool }
		Mounts []struct{ Type string }
	}
	// the database is now installed locally; an old container left stopped as a backup doesn't count
	if err := s.docker.get(ctx, "/containers/yesnas-postgres/json", nil, &c); err != nil || !c.State.Running {
		return false
	}
	for _, m := range c.Mounts {
		if m.Type == "volume" {
			return true
		}
	}
	return false
}

// engineRoot is where Docker's data goes when the Docker folder is dir; empty means the system default.
func engineRoot(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, ".engine")
}

// placed records dir as the Docker folder, and remembers the one before.
func (s *Service) placed(ctx context.Context, dir string) error {
	if err := s.changePrefs(ctx, func(p *Prefs) {
		if p.Dir != "" && p.Dir != dir && !slices.Contains(p.Past, p.Dir) {
			p.Past = append(slices.Clone(p.Past), p.Dir)
		}
		p.Dir, p.Shift = dir, nil
	}); err != nil {
		return err
	}
	s.rec.Record(events.Info, source, "Changed the Docker folder to "+s.place())
	return nil
}

// shift moves Docker's data to dir in the background. The caller holds s.moving, which is released at the end.
func (s *Service) shift(ctx context.Context, dir string, then func()) error {
	// written first: if YesNAS restarts in the middle, it knows what the helper is doing
	if err := s.changePrefs(ctx, func(p *Prefs) { p.Shift = &dir }); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"root": engineRoot(dir)})
	var now admin.EngineProgress
	if err == nil {
		err = storage.AskHelper(ctx, "docker/move", body, &now)
	}
	if err != nil {
		_ = s.changePrefs(ctx, func(p *Prefs) { p.Shift = nil })
		return err
	}
	s.shifting.Store(&now)
	go s.followEngine(context.WithoutCancel(ctx), dir, then)
	return nil
}

// resumeEngine goes on watching a move that was running when YesNAS stopped.
func (s *Service) resumeEngine(ctx context.Context) bool {
	dir := s.prefs.Load().Shift
	if dir == nil || !s.moving.TryLock() {
		return false
	}
	s.shifting.Store(&admin.EngineProgress{Busy: true})
	go s.followEngine(ctx, *dir, s.moving.Unlock)
	return true
}

func (s *Service) followEngine(ctx context.Context, dir string, then func()) {
	defer then()
	defer s.shifting.Store(nil)
	to := dir
	if to == "" {
		to = s.base()
	}
	_, step, end := s.tasks.BeginReport(source, "Move Docker", "To "+to)
	var now admin.EngineProgress
	for {
		// while the helper restarts it doesn't answer; what it does then is written down, so it goes on
		if err := storage.AskHelper(ctx, "docker/progress", []byte("{}"), &now); err == nil {
			if !now.Busy {
				break
			}
			s.shifting.Store(&now)
			step(now.Pct, now.Step)
		}
		select {
		case <-ctx.Done():
			return // YesNAS stops; the task ends with it and starts again with it
		case <-time.After(2 * time.Second):
		}
	}
	ctx = context.WithoutCancel(ctx)
	err := error(nil)
	if b, e := os.ReadFile(admin.DaemonFile); now.Error != "" {
		err = errors.New(now.Error)
	} else if !movedTo(b, e, dir) {
		err = errors.New("Docker is still in the old folder")
	}
	if err != nil {
		_ = s.changePrefs(ctx, func(p *Prefs) { p.Shift = nil })
		s.rec.Record(events.Error, source, "Couldn't move Docker: "+err.Error())
	} else if err = s.placed(ctx, dir); err == nil {
		for _, w := range now.Warn {
			s.rec.Record(events.Warn, source, w)
		}
	}
	s.reload(ctx)
	end(err)
}

// movedTo says the Docker settings name the data folder that belongs to dir.
func movedTo(daemon []byte, err error, dir string) bool {
	var d struct {
		Root string `json:"data-root"`
	}
	if err == nil && json.Unmarshal(daemon, &d) != nil || err != nil && !os.IsNotExist(err) {
		return false
	}
	if dir == "" {
		return d.Root == ""
	}
	return d.Root == filepath.Join(engineRoot(dir), "docker")
}

// setEngine makes Docker start over in the data directory under dir (empty restores the default), for when the one it used is gone; it restarts Docker.
func setEngine(ctx context.Context, dir string) error {
	body, err := json.Marshal(admin.Request{Root: engineRoot(dir)})
	if err != nil {
		return err
	}
	if _, err := storage.CallHelper(ctx, "system/docker-root", body); err != nil {
		if strings.Contains(err.Error(), "Unknown action") {
			return errors.New("The system helper needs an update: " + storage.SetupCommand())
		}
		return err
	}
	return nil
}

// watchEngine checks the data directory every minute: if it is gone, log an error to prompt resetting it; if it is back and Docker isn't running, start it.
// At boot the storage pool is mounted later than Docker, which gives up because it can't see the directory; this makes up for it.
func (s *Service) watchEngine(ctx context.Context) {
	e := s.dataDir()
	if s.shifting.Load() != nil {
		return
	}
	if e == "" {
		s.missing = false
		return
	}
	if s.lost() != "" {
		if !s.missing {
			s.missing = true
			s.rec.Record(events.Error, source, fmt.Sprintf("Couldn't find the Docker folder %s, so Docker wasn't started. The storage pool may be unmounted or deleted. Set it up again in System > Docker.", e))
		}
		return
	}
	s.missing = false
	var info struct{ ID string }
	if err := s.docker.get(ctx, "/info", nil, &info); err == nil {
		return
	}
	if _, err := storage.CallHelper(ctx, "system/docker-start", []byte("{}")); err != nil {
		slog.Warn("start docker", "err", err)
		return
	}
	s.rec.Record(events.Info, source, "The Docker folder is ready. Docker started.")
}
