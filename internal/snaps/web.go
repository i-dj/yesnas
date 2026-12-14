package snaps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
	"yesnas/internal/settings"
	"yesnas/internal/storage"
)

const (
	source   = "Snapshots"
	prefsKey = "snaps"
)

var every = map[string]string{"hour": "Hourly", "day": "Daily", "week": "Weekly"}

type Recorder interface {
	Record(level events.Level, source, msg string)
	RecordAt(t int64, level events.Level, source, msg string)
}

type Jobs interface {
	BeginProgress(source, name, detail string) (step func(pct float64), end func(error))
	Log(source, key, name, detail string, at int64, err error, most int)
}

type Layout interface{ Layout() *storage.Layout }

// Cloner shares the cloned folder with the same permissions as the original; does nothing if the original is not shared.
type Cloner interface {
	Clone(ctx context.Context, from, to, name string) error
}

// Service is the web side: forwards to the root component, and records events and background tasks.
type Service struct {
	disks  Layout
	rec    Recorder
	tasks  Jobs
	shares Cloner
	prefs  *settings.Store
}

func NewService(d Layout, r Recorder, t Jobs, c Cloner, p *settings.Store) *Service {
	return &Service{d, r, t, c, p}
}

// noted is the automatic snapshots already recorded.
type noted struct {
	T     int64  `json:"t"` // time of the latest one
	Error string `json:"error"`
}

// Run records the results of automatic snapshots: they happen in the root component, and this checks on them periodically.
func (s *Service) Run(ctx context.Context) error {
	seen := map[string]noted{}
	if err := s.prefs.Load(ctx, prefsKey, &seen); err != nil {
		slog.Error("load noted snapshots", "err", err)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(20 * time.Second):
		}
		if !storage.HelperReady(ctx) || s.disks.Layout() == nil {
			continue
		}
		out, err := ask(ctx, "list", Request{})
		if err != nil || !s.review(out.Pools, seen, time.Now()) {
			continue
		}
		if err := s.prefs.Save(ctx, prefsKey, seen); err != nil {
			slog.Error("save noted snapshots", "err", err)
		}
	}
}

// review records new automatic snapshots and failures; returns true if anything changed.
func (s *Service) review(pools map[string]Pool, seen map[string]noted, now time.Time) (changed bool) {
	for id, p := range pools {
		old, ok := seen[id]
		if !ok { // a newly attached storage pool may already have many; earlier ones are not recorded retroactively
			old.T = now.Add(-2 * time.Hour).UnixMilli()
		}
		n := noted{T: old.T}
		name, detail := s.pool(id).Name, fmt.Sprintf("%s · Keep for %d days", every[p.Policy.Every], p.Policy.Keep)
		for _, x := range slices.Backward(p.Snaps) { // oldest to newest
			if x.Auto && x.T > n.T {
				n.T = x.T
				s.rec.RecordAt(x.T, events.OK, source, "Took an automatic snapshot of "+name)
				s.tasks.Log("Storage", "snap:"+id, "Automatic snapshot of "+name, detail, x.T, nil, 24)
			}
		}
		if strings.HasPrefix(p.Error, "Automatic snapshot") {
			n.Error = p.Error
			if n.Error != old.Error {
				s.rec.Record(events.Error, source, fmt.Sprintf("Automatic snapshot of %s failed: %s", name, strings.TrimPrefix(p.Error, "Automatic snapshot failed: ")))
				s.tasks.Log("Storage", "snap:"+id, "Automatic snapshot of "+name, detail, now.UnixMilli(), errors.New(strings.TrimPrefix(p.Error, "Automatic snapshot failed: ")), 24)
			}
		}
		if !ok || n != old {
			seen[id], changed = n, true
		}
	}
	return changed
}

func ask(ctx context.Context, action string, r Request) (out Reply, err error) {
	if !storage.HelperReady(ctx) {
		return out, errors.New("The system helper isn't running or needs an update: " + storage.SetupCommand())
	}
	body, err := json.Marshal(r)
	if err != nil {
		return out, err
	}
	err = storage.AskHelper(ctx, "snaps/"+action, body, &out)
	return out, err
}

func (s *Service) pool(id string) storage.Pool {
	if l := s.disks.Layout(); l != nil {
		if i := slices.IndexFunc(l.Pools, func(p storage.Pool) bool { return p.ID == id }); i >= 0 {
			return l.Pools[i]
		}
	}
	return storage.Pool{Name: "Storage pool"}
}

// Browsable is the snapshot folders allowed to be browsed in Files: storage pool name → path.
func (s *Service) Browsable(ctx context.Context) map[string]string {
	res := map[string]string{}
	out, err := ask(ctx, "list", Request{})
	if err != nil {
		return res
	}
	for id, p := range out.Pools {
		if x := s.pool(id); p.Policy.Browse && len(p.Snaps) > 0 && x.Mount != "" {
			res[x.Name] = filepath.Join(x.Mount, Folder)
		}
	}
	return res
}

// Oldest is the time of the earliest snapshot in each storage pool: mount location → milliseconds; those without snapshots are not in it.
func (s *Service) Oldest(ctx context.Context) map[string]int64 {
	res := map[string]int64{}
	out, err := ask(ctx, "list", Request{})
	if err != nil {
		return res
	}
	for id, p := range out.Pools {
		if mount := s.pool(id).Mount; mount != "" {
			for _, x := range p.Snaps {
				if res[mount] == 0 || x.T < res[mount] {
					res[mount] = x.T
				}
			}
		}
	}
	return res
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/snaps", func(w http.ResponseWriter, r *http.Request) {
		if !storage.HelperReady(r.Context()) {
			httpx.JSON(w, map[string]any{"pools": map[string]Pool{}, "setup": storage.SetupCommand()})
			return
		}
		reply(w)(ask(r.Context(), "list", Request{}))
	})
	mux.HandleFunc("POST /api/v1/snaps/{action}", func(w http.ResponseWriter, r *http.Request) {
		var q Request
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&q) != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		action := r.PathValue("action")
		ctx := context.WithoutCancel(r.Context())
		out, err := ask(ctx, action, q)
		if err == nil {
			s.note(action, q)
		}
		reply(w)(out, err)
	})
}

func reply(w http.ResponseWriter) func(Reply, error) {
	return func(out Reply, err error) {
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		for id, p := range out.Pools {
			p.Error = i18n.T(i18n.Of(w), p.Error) // why the schedule or restore failed
			out.Pools[id] = p
		}
		httpx.JSON(w, out)
	}
}

func (s *Service) note(action string, q Request) {
	p := s.pool(q.Pool)
	switch action {
	case "create":
		if q.Name == "" {
			s.rec.Record(events.OK, source, fmt.Sprintf("Took a snapshot of %s", p.Name))
		} else {
			s.rec.Record(events.OK, source, fmt.Sprintf("Created snapshot %[2]s on %[1]s", p.Name, q.Name))
		}
	case "delete":
		s.rec.Record(events.Info, source, fmt.Sprintf("Deleted %[2]d snapshots on %[1]s", p.Name, len(q.IDs)))
	case "policy":
		s.rec.Record(events.Info, source, fmt.Sprintf("Changed snapshot settings for %s", p.Name))
	case "lock":
		if q.Locked {
			s.rec.Record(events.Info, source, fmt.Sprintf("Locked %[2]d snapshots on %[1]s", p.Name, len(q.IDs)))
		} else {
			s.rec.Record(events.Info, source, fmt.Sprintf("Unlocked %[2]d snapshots on %[1]s", p.Name, len(q.IDs)))
		}
	case "restore":
		s.rec.Record(events.Info, source, fmt.Sprintf("Started restoring from a snapshot of %s", p.Name))
		go s.follow(p, q)
	}
}

// follow shows a restore in the root component as a background task, and shares after a clone finishes.
func (s *Service) follow(p storage.Pool, q Request) {
	word, detail := "Restore", "All content"
	names := slices.Clone(q.Dirs)
	if i := slices.Index(names, top); i >= 0 {
		names[i] = "Files outside folders"
		if q.Kind == "clone" {
			names[i] = detail
		}
	}
	if q.Kind == "clone" {
		word, detail = "Clone", strings.Join(names, ", ")+" → "+q.Name
	} else if q.Kind == "dirs" {
		detail = strings.Join(names, ", ")
	}
	step, end := s.tasks.BeginProgress("Storage", fmt.Sprintf("%s snapshot of %s", word, p.Name), q.IDs[0]+" · "+detail)
	ctx, lost := context.Background(), 0
	for {
		time.Sleep(time.Second)
		out, err := ask(ctx, "list", Request{})
		x, ok := out.Pools[q.Pool]
		if err != nil || !ok {
			if lost++; lost < 60 {
				continue
			}
			err = errors.New("The system helper isn't responding. The result is unknown.")
		} else if x.Busy != "" {
			lost = 0
			if x.Pct > 0 {
				step(x.Pct)
			}
			continue
		} else if x.Error != "" {
			err = errors.New(x.Error)
		} else if q.Kind == "clone" && q.Dirs[0] != top {
			name := strings.TrimSpace(q.Name)
			err = s.shares.Clone(ctx, filepath.Join(p.Mount, q.Dirs[0]), filepath.Join(p.Mount, name), name)
		}
		end(err)
		if err != nil {
			s.rec.Record(events.Error, source, p.Name+" "+err.Error())
		} else {
			s.rec.Record(events.OK, source, fmt.Sprintf("%[1]s: %[2]s snapshot finished: %[3]s", p.Name, word, detail))
		}
		return
	}
}

/* -- for ransomware protection -- */

// poolAt is the storage pool containing path that supports snapshots.
func (s *Service) poolAt(path string) (best storage.Pool, ok bool) {
	l := s.disks.Layout()
	if l == nil {
		return best, false
	}
	for _, p := range l.Pools {
		if p.Mount != "" && p.FS == "btrfs" && (path == p.Mount || strings.HasPrefix(path, p.Mount+"/")) && len(p.Mount) > len(best.Mount) {
			best, ok = p, true
		}
	}
	return best, ok
}

// Root is the mount location of the storage pool containing path; empty if snapshots are not supported.
func (s *Service) Root(path string) string {
	p, _ := s.poolAt(path)
	return p.Mount
}

// Take takes a locked snapshot of the storage pool containing path; does nothing if snapshots are not supported.
func (s *Service) Take(ctx context.Context, path, name string) error {
	p, ok := s.poolAt(path)
	if !ok {
		return nil
	}
	_, err := ask(ctx, "create", Request{Pool: p.ID, Name: name, Locked: true})
	return err
}

// Plans is whether each snapshot-capable storage pool has automatic snapshots on: mount location → on or off.
func (s *Service) Plans(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	r, err := ask(ctx, "list", Request{})
	if err != nil {
		return out
	}
	for id, x := range r.Pools {
		if p := s.pool(id); p.Mount != "" {
			out[p.Mount] = x.Policy.On
		}
	}
	return out
}

// Recover restores files from the latest snapshot before before, then deletes drop; paths are all relative to the storage pool. It returns which snapshot was used.
func (s *Service) Recover(ctx context.Context, root string, before int64, files, drop []string) (string, error) {
	p, ok := s.poolAt(root)
	if !ok {
		return "", errors.New("This pool doesn't support snapshots")
	}
	r, err := ask(ctx, "list", Request{})
	if err != nil {
		return "", err
	}
	for _, x := range r.Pools[p.ID].Snaps { // newest first
		if x.T < before {
			_, err := ask(ctx, "restore", Request{Pool: p.ID, IDs: []string{x.ID}, Kind: "files", Dirs: files, Drop: drop, PreSnap: true})
			return x.Name, err
		}
	}
	return "", errors.New("There's no snapshot from before the incident. Restore from a backup instead.")
}
