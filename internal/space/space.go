// Package space analyzes what uses the space, why it grew recently, and what can be cleaned up. Read-only.
package space

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"yesnas/internal/httpx"
	"yesnas/internal/storage"
)

const (
	day   = 24 * time.Hour
	fresh = time.Hour // results older than this are recomputed on open
)

var windows = []int{7, 30}

// Sample is the usage of one storage on one day.
type Sample struct {
	Used  int64            `json:"used"`
	Free  int64            `json:"free"`
	Kinds map[string]int64 `json:"kinds"`
}

// Source is a kind of content that took more space; Dir is the main folder it is in.
type Source struct {
	Kind  string `json:"kind"`
	Bytes int64  `json:"bytes"`
	Dir   string `json:"dir,omitempty"`
}

// Growth is the change over a period.
type Growth struct {
	Days int `json:"days"`
	// Exact true means net growth; when records are too short, it is computed from file creation times, counting only additions and not subtracting deletions
	Exact   bool     `json:"exact"`
	Total   int64    `json:"total"`
	Sources []Source `json:"sources"`
	Left    int      `json:"left,omitempty"` // days until the first storage to fill up runs out
	Full    string   `json:"full,omitempty"` // which storage that is
}

// Tip is space that can be freed.
type Tip struct {
	Kind  string `json:"kind"` // dupes builds images trash snaps logs
	Bytes int64  `json:"bytes"`
	Count int    `json:"count,omitempty"`
}

type Report struct {
	At     int64    `json:"at"`
	Growth []Growth `json:"growth"`
	Tips   []Tip    `json:"tips"`
	Dupes  []Dupe   `json:"dupes"`
	Items  []Item   `json:"items,omitempty"` // content taking space, for AI analysis
	Roots  []Root   `json:"roots"`           // each storage
	// Folders are the largest folders, largest first; a folder is always larger than its contents, so the parent is always included
	Folders []Item `json:"folders"`
	Files   []Item `json:"files"` // large files
}

// Root is the current usage of one storage.
type Root struct {
	Name   string                      `json:"name"`
	Path   string                      `json:"path"`
	Used   int64                       `json:"used"`
	Free   int64                       `json:"free"`
	Kinds  map[string]int64            `json:"kinds"`
	System bool                        `json:"system,omitempty"`
	Growth []Growth                    `json:"growth"` // this storage's own change
	Months map[string]map[string]int64 `json:"months"` // new content per month over the last 12 months: year-month → type → bytes
	Ages   []int64                     `json:"ages"`   // by last modified: within a month, half a year, a year, three years, older
	Clean  []Group                     `json:"clean"`
}

type Layout interface{ Layout() *storage.Layout }

// Docker is the space used by containers.
type Docker struct {
	Total  int64         // images, containers, volumes and build cache
	Builds int64         // build cache that can be cleaned
	Idle   int64         // images no container uses
	New    map[int]int64 // added in the last this-many days
	Binds  []string      // folders the containers write to themselves
	Dirs   []string      // folders holding app configuration
}

type Service struct {
	db    *sql.DB
	disks Layout
	// returns an error when Docker cannot be queried
	Docker func(ctx context.Context, windows []int) (Docker, error)
	// Snaps is the time of the oldest snapshot in storage pools that have snapshots, mount path → milliseconds
	Snaps func(ctx context.Context) map[string]int64
	// Keep is folders in use by VMs and the like
	Keep func() []string

	mu   sync.Mutex
	last *Report
	busy bool
}

func New(ctx context.Context, db *sql.DB, d Layout) (*Service, error) {
	s := &Service{db: db, disks: d}
	var b []byte
	err := db.QueryRowContext(ctx, `SELECT data->'report' FROM space ORDER BY day DESC LIMIT 1`).Scan(&b)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if len(b) > 0 {
		_ = json.Unmarshal(b, &s.last)
	}
	return s, nil
}

// Run records once a day.
func (s *Service) Run(ctx context.Context) error {
	for wait := 5 * time.Minute; ; wait = time.Hour {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		if s.age() > day-2*time.Hour {
			s.refresh(ctx)
		}
	}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/space", func(w http.ResponseWriter, r *http.Request) {
		stale, missing := s.age() > fresh, s.missing()
		switch {
		case stale:
			go s.refresh(context.WithoutCancel(r.Context()))
		case missing:
			go s.fill(context.WithoutCancel(r.Context()))
		}
		s.mu.Lock()
		var last *Report
		if s.last != nil {
			r := *s.last
			r.Items, last = nil, &r
		}
		out := map[string]any{"report": last, "busy": s.busy || stale || missing || last == nil}
		s.mu.Unlock()
		httpx.Big(w, r, out)
	})
	mux.HandleFunc("GET /api/v1/space/history", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.history(r.Context(), r.URL.Query().Get("path"))
		if err != nil {
			slog.Warn("space history", "err", err)
			httpx.Fail(w, http.StatusInternalServerError, "Can't read the usage history")
			return
		}
		httpx.JSON(w, list)
	})
	// recompute right after cleanup
	mux.HandleFunc("POST /api/v1/space/scan", func(w http.ResponseWriter, r *http.Request) {
		go s.refresh(context.WithoutCancel(r.Context()))
		httpx.JSON(w, struct{}{})
	})
}

// Forget drops a storage's statistics and usage records: after a format or delete its contents are gone, so the old breakdown, growth and age data are wrong.
// It is absent from the results on next open and is recounted immediately.
func (s *Service) Forget(path string) {
	s.mu.Lock()
	if s.last != nil {
		r := *s.last
		r.Roots = slices.DeleteFunc(slices.Clone(r.Roots), func(x Root) bool { return x.Path == path })
		r.Folders = slices.DeleteFunc(slices.Clone(r.Folders), func(x Item) bool { return within(x.Path, path) })
		r.Files = slices.DeleteFunc(slices.Clone(r.Files), func(x Item) bool { return within(x.Path, path) })
		r.Dupes = nil
		r.At = 0
		s.last = &r
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(ctx, `UPDATE space SET data = data #- ARRAY['roots', $1]::text[] WHERE data->'roots' ? $1`, path); err != nil {
		slog.Warn("space forget", "path", path, "err", err)
	}
}

// counted means this storage pool is counted
func counted(p storage.Pool) bool {
	return p.Mount != "" && (!p.System || p.Mount == "/") && !strings.HasPrefix(p.Mount, "/boot")
}

// missing means a storage pool is not in the last result, such as one just created or mounted, so it need not wait for the next count
func (s *Service) missing() bool {
	l := s.disks.Layout()
	s.mu.Lock()
	defer s.mu.Unlock()
	if l == nil || s.last == nil {
		return false
	}
	for _, p := range l.Pools {
		if counted(p) && !slices.ContainsFunc(s.last.Roots, func(r Root) bool { return r.Path == p.Mount }) {
			return true
		}
	}
	return false
}

func (s *Service) age() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil || s.last.Items == nil {
		return 1000 * day
	}
	return time.Since(time.UnixMilli(s.last.At))
}

func (s *Service) refresh(ctx context.Context) {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return
	}
	s.busy = true
	s.mu.Unlock()
	r, err := s.report(ctx, time.Now())
	if err != nil && ctx.Err() == nil {
		slog.Warn("space", "err", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
	if err == nil {
		s.last = r
	}
}

// fill counts only storage pools not in the last result (just created, mounted or formatted) and merges them into it.
// A full recount scans the system drive and all other storage; a new pool is nearly empty and need not wait for it;
// duplicate files, large files and the total growth are computed at the next full count.
func (s *Service) fill(ctx context.Context) {
	l := s.disks.Layout()
	s.mu.Lock()
	if s.busy || l == nil || s.last == nil {
		s.mu.Unlock()
		return
	}
	s.busy = true
	have := s.last.Roots
	s.mu.Unlock()
	now := time.Now()
	var add []Root
	for _, p := range l.Pools {
		if !counted(p) || slices.ContainsFunc(have, func(r Root) bool { return r.Path == p.Mount }) {
			continue
		}
		x := scan(ctx, p.Mount, now, nil)
		if ctx.Err() != nil {
			break
		}
		used := int64(p.Used)
		if n := used - sum(x.kinds); n > 0 {
			x.kinds["system"] = n
		}
		root := Root{Name: p.Name, Path: p.Mount, Used: used, Free: int64(p.Free), Kinds: x.kinds, System: p.System, Months: x.months, Ages: x.ages, Clean: groups(x.clean)}
		sample := map[string]Sample{p.Mount: {used, int64(p.Free), x.kinds}}
		for _, w := range windows {
			old, err := s.before(ctx, now, w)
			if err != nil {
				slog.Warn("space fill", "err", err)
			}
			root.Growth = append(root.Growth, grow(w, sample, old, map[string]string{p.Mount: p.Name}, x.born[w]))
		}
		add = append(add, root)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
	if s.last != nil && len(add) > 0 {
		r := *s.last
		r.Roots = append(slices.Clone(r.Roots), add...)
		s.last = &r
	}
}

func (s *Service) report(ctx context.Context, now time.Time) (*Report, error) {
	l := s.disks.Layout()
	if l == nil {
		return nil, errors.New("storage not ready")
	}
	docker, err := s.Docker(ctx, windows)
	if err != nil {
		slog.Debug("space docker", "err", err)
	}
	snaps := s.Snaps(ctx)
	roots, names := map[string]Sample{}, map[string]string{}
	born := tally{}
	each := map[string]tally{} // new content per storage
	r := &Report{At: now.UnixMilli(), Growth: []Growth{}, Tips: []Tip{}, Dupes: []Dupe{}, Roots: []Root{}}
	var waste, trash, held int64
	dirs, big, taken := map[string]*folder{}, []Item{}, slices.Concat(s.Keep(), docker.Dirs, swaps())
	for _, b := range docker.Binds {
		// when the whole storage is given to a container, not everything in it can be said to be in use
		if !slices.ContainsFunc(l.Pools, func(p storage.Pool) bool { return p.Mount == b }) {
			taken = append(taken, b)
		}
	}
	for _, p := range l.Pools {
		if !counted(p) {
			continue
		}
		x := scan(ctx, p.Mount, now, docker.Binds)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		used := int64(p.Used)
		if p.System && docker.Total > 0 {
			x.kinds["docker"] = docker.Total
		}
		if snaps[p.Mount] > 0 && !x.partial {
			// data shared between snapshots is not counted in any one of them, so use the total minus current files; metadata is about 1%
			if n := used - used/100 - sum(x.kinds); n > used/50 {
				x.kinds["snaps"] = n
				held += n
				for _, w := range windows {
					if time.UnixMilli(snaps[p.Mount]).After(now.Add(-time.Duration(w) * day)) {
						x.born.add(w, "snaps", "", n)
					}
				}
			}
		}
		if n := used - sum(x.kinds); n > 0 {
			x.kinds["system"] = n
		}
		roots[p.Mount], names[p.Mount] = Sample{used, int64(p.Free), x.kinds}, p.Name
		r.Roots = append(r.Roots, Root{Name: p.Name, Path: p.Mount, Used: used, Free: int64(p.Free), Kinds: x.kinds, System: p.System, Months: x.months, Ages: x.ages, Clean: groups(x.clean)})
		each[p.Mount] = x.born
		born.merge(x.born)
		trash += x.kinds["trash"]
		maps.Copy(dirs, x.dirs)
		big, taken = append(big, x.big...), append(taken, x.backups...)
		for _, d := range x.dupes(ctx) {
			waste += d.Size * int64(len(d.Paths)-1)
			r.Dupes = append(r.Dupes, d)
		}
	}
	for w, n := range docker.New {
		born.add(w, "docker", "", n)
		if each["/"] != nil {
			each["/"].add(w, "docker", "", n)
		}
	}
	for _, w := range windows {
		old, err := s.before(ctx, now, w)
		if err != nil {
			return nil, err
		}
		r.Growth = append(r.Growth, grow(w, roots, old, names, born[w]))
		for i, x := range r.Roots {
			r.Roots[i].Growth = append(x.Growth, grow(w, map[string]Sample{x.Path: roots[x.Path]}, old, names, each[x.Path][w]))
		}
	}
	count := len(r.Dupes)
	slices.SortFunc(r.Dupes, func(a, b Dupe) int { return cmp.Compare(b.waste(), a.waste()) })
	r.Dupes = r.Dupes[:min(count, 200)]
	least := map[string]int64{"dupes": 100e6, "builds": 500e6, "images": 500e6, "trash": 500e6, "snaps": 1e9, "logs": 2e9}
	for _, t := range []Tip{{"dupes", waste, count}, {"builds", docker.Builds, 0}, {"images", docker.Idle, 0}, {"trash", trash, 0}, {"snaps", held, 0}, {"logs", logs(), 0}} {
		if t.Bytes >= least[t.Kind] {
			r.Tips = append(r.Tips, t)
		}
		if t.Bytes > 0 && t.Kind != "dupes" {
			r.Items = append(r.Items, Item{Kind: t.Kind, Bytes: t.Bytes})
		}
	}
	free, busy := []Item{}, []Item{}
	for _, x := range big {
		if x.Used = touches(x.Path, taken); x.Used {
			busy = append(busy, x)
		} else {
			free = append(free, x)
		}
	}
	r.Folders, r.Files = folders(dirs, taken), largest(slices.Clone(big), mostFiles)
	r.Items = slices.Concat(r.Items, pick(dirs, taken), systemCaches(ctx), largest(free, mostRest), largest(busy, mostUsed))
	for _, d := range r.Dupes[:min(len(r.Dupes), mostRest)] {
		r.Items = append(r.Items, Item{Kind: "dupes", Paths: d.Paths, Bytes: d.waste()})
	}
	r.Items = label(r.Items)
	slices.SortFunc(r.Tips, func(a, b Tip) int { return cmp.Compare(b.Bytes, a.Bytes) })
	b, err := json.Marshal(map[string]any{"roots": roots, "report": r})
	if err != nil {
		return nil, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO space (day, data) VALUES ($1, $2) ON CONFLICT (day) DO UPDATE SET data = excluded.data`, now.Format(time.DateOnly), string(b)); err != nil {
		return nil, err
	}
	// keep only the latest result; keep usage for a little over a year
	_, err = s.db.ExecContext(ctx, `UPDATE space SET data = data - 'report' WHERE day < $1 AND data ? 'report'`, now.Format(time.DateOnly))
	if err == nil {
		_, err = s.db.ExecContext(ctx, `DELETE FROM space WHERE day < $1`, now.AddDate(0, 0, -400).Format(time.DateOnly))
	}
	return r, err
}

// before is the usage w days ago; empty when there was no record then. The NAS may have been off in between, so look back a few extra days.
func (s *Service) before(ctx context.Context, now time.Time, w int) (map[string]Sample, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT data->'roots' FROM space WHERE day <= $1 AND day >= $2 ORDER BY day DESC LIMIT 1`,
		now.AddDate(0, 0, -w).Format(time.DateOnly), now.AddDate(0, 0, -w-2).Format(time.DateOnly)).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]Sample{}
	return out, json.Unmarshal(b, &out)
}

// grow computes net growth when earlier records exist, otherwise uses newly added files.
func grow(w int, now, old map[string]Sample, names map[string]string, born map[string]map[string]int64) Growth {
	g := Growth{Days: w, Exact: old != nil, Sources: []Source{}}
	more := map[string]int64{}
	if !g.Exact {
		for k, dirs := range born {
			more[k] = dirs[""]
			g.Total += dirs[""]
		}
	}
	for root, a := range now {
		b, ok := old[root]
		if !ok { // a newly added storage pool; what it already held is not growth
			continue
		}
		g.Total += a.Used - b.Used
		for k, n := range a.Kinds {
			more[k] += n - b.Kinds[k]
		}
		for k, n := range b.Kinds {
			if _, ok := a.Kinds[k]; !ok {
				more[k] -= n
			}
		}
		if n := a.Used - b.Used; n > 0 {
			if left := int(float64(a.Free) / float64(n) * float64(w)); g.Full == "" || left < g.Left {
				g.Left, g.Full = left, names[root]
			}
		}
	}
	for k, n := range more {
		if n >= max(50e6, g.Total/200) {
			g.Sources = append(g.Sources, Source{k, n, mainly(born[k])})
		}
	}
	slices.SortFunc(g.Sources, func(a, b Source) int { return cmp.Compare(b.Bytes, a.Bytes) })
	return g
}

func sum(m map[string]int64) (n int64) {
	for _, x := range m {
		n += x
	}
	return n
}

// Point is one storage's usage on one day.
type Point struct {
	Day  string `json:"day"`
	Used int64  `json:"used"`
	Free int64  `json:"free"`
}

// history is the daily usage of the storage at path, up to a little over a year, oldest first.
func (s *Service) history(ctx context.Context, path string) ([]Point, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT day, (data->'roots'->$1->>'used')::bigint, (data->'roots'->$1->>'free')::bigint
		FROM space WHERE data->'roots' ? $1 ORDER BY day`, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		var day time.Time
		if err := rows.Scan(&day, &p.Used, &p.Free); err != nil {
			return nil, err
		}
		p.Day = day.Format(time.DateOnly)
		out = append(out, p)
	}
	return out, rows.Err()
}

// groups are sorted by usage from largest to smallest, listing at most 200 files per kind.
func groups(m map[string]*Group) []Group {
	out := []Group{}
	for _, g := range m {
		slices.SortFunc(g.Items, func(a, b Item) int { return cmp.Compare(b.Bytes, a.Bytes) })
		g.Items = g.Items[:min(len(g.Items), 200)]
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b Group) int { return cmp.Compare(b.Bytes, a.Bytes) })
	return out
}
