package containers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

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

// selfInside means YesNAS's own database sits in a Docker volume: after changing the Docker directory it stays where it was, and YesNAS can no longer find its own data.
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

// setEngine makes Docker use the data directory under dir (empty restores the default); it restarts Docker.
func setEngine(ctx context.Context, dir string) error {
	root := ""
	if dir != "" {
		root = filepath.Join(dir, ".engine")
	}
	body, err := json.Marshal(admin.Request{Root: root})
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
