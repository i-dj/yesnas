// Package advisor uses a large model to look at the NAS's own statistics: what can be cleaned up, and the weekly status report.
// Only names, sizes and run records are sent, never file contents; the AI only gives advice and cannot operate anything.
package advisor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
	"yesnas/internal/settings"
	"yesnas/internal/space"
	"yesnas/internal/sys"
)

const (
	key      = "advisor"
	source   = "Weekly report"
	keepWeek = 60
	again    = 6 * time.Hour // how long to wait before retrying after a failure
	hour     = 9             // the report is produced at this hour every Monday
)

type Space interface {
	Latest(ctx context.Context) (*space.Report, error)
	Now(kind string) int64
}

type Recorder interface {
	Record(level events.Level, source, msg string)
}

type Service struct {
	ctx   context.Context
	db    *sql.DB
	store *settings.Store
	room  Space
	rec   Recorder
	// Facts is other data used to write the report: drives, backups, containers and so on
	Facts map[string]func(ctx context.Context) any

	saving sync.Mutex
	mu     sync.Mutex
	cfg    Config
	busy   map[string]bool
	errs   map[string]string
	clean  *Clean
	weeks  []Week // newest first
	tried  time.Time
}

func New(ctx context.Context, db *sql.DB, p *settings.Store, room Space, rec Recorder) (*Service, error) {
	s := &Service{ctx: ctx, db: db, store: p, room: room, rec: rec, busy: map[string]bool{}, errs: map[string]string{}}
	if err := p.Load(ctx, key, &s.cfg); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT kind, data FROM advice ORDER BY at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var b []byte
		if err := rows.Scan(&k, &b); err != nil {
			return nil, err
		}
		if k == "clean" && s.clean == nil {
			_ = json.Unmarshal(b, &s.clean)
		}
		var w Week
		if k == "week" && json.Unmarshal(b, &w) == nil {
			s.weeks = append(s.weeks, w)
		}
	}
	return s, rows.Err()
}

// due is the time the latest report was due: local Monday morning.
func due(now time.Time) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, hour, 0, 0, 0, now.Location())
	if t.After(now) {
		t = t.AddDate(0, 0, -7)
	}
	return t
}

func (c Config) now() time.Time {
	return sys.Now()
}

func (s *Service) Run(ctx context.Context) error {
	tick := time.NewTicker(10 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		s.mu.Lock()
		now := s.cfg.now()
		start := s.cfg.Weekly && time.Since(s.tried) > again && (len(s.weeks) == 0 || s.weeks[0].At < due(now).UnixMilli())
		s.mu.Unlock()
		if start {
			clean, week := s.claim("clean"), s.claim("week")
			s.both(ctx, clean, week, true)
		}
	}
}

// both analyzes space first and then writes the report; the report uses the earlier conclusions.
func (s *Service) both(ctx context.Context, clean, week, tell bool) {
	s.mu.Lock()
	s.tried = time.Now()
	s.mu.Unlock()
	if clean {
		s.work(ctx, "clean", false)
	}
	if week {
		s.work(ctx, "week", tell)
	}
}

// claim takes the slot first so the web page shows that analysis is running right away; only after claiming can work run.
func (s *Service) claim(what string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[what] || s.cfg.Kind == "" && what != "week" {
		return false
	}
	s.busy[what] = true
	return true
}

func (s *Service) work(ctx context.Context, what string, tell bool) {
	s.mu.Lock()
	cfg, old := s.cfg, s.clean
	s.mu.Unlock()

	err := errors.New("AI is disconnected")
	if cfg.Kind != "" || what == "week" {
		err = s.think(ctx, what, cfg, old, tell)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, what)
	delete(s.errs, what)
	if err != nil && ctx.Err() == nil {
		s.errs[what] = err.Error()
		slog.Warn("advisor", "what", what, "err", err)
	}
}

func (s *Service) think(ctx context.Context, what string, cfg Config, old *Clean, tell bool) error {
	r, err := s.room.Latest(ctx)
	if err != nil {
		return err
	}
	now := cfg.now()
	if what == "clean" {
		if cfg.Kind == "" {
			return errors.New("AI is disconnected")
		}
		var pools any
		if f := s.Facts["pools"]; f != nil {
			pools = f(ctx)
		}
		var a cleanReply
		if err := cfg.ask(ctx, cleanPrompt, cleanFacts(r, pools, now), cleanSchema(), &a); err != nil {
			return err
		}
		c := settle(a, r.Items, now.UnixMilli())
		if err := s.keep(ctx, what, now, c, 1); err != nil {
			return err
		}
		s.mu.Lock()
		s.clean = c
		s.mu.Unlock()
		return nil
	}
	facts, err := s.weekFacts(ctx, now, r, old)
	if err != nil {
		slog.Error("advisor facts", "err", err)
		return errors.New("The database isn't available right now. Try again later.")
	}
	// without an AI, or if it fails, write by rules so the report never stops; the AI's error is still shown
	var w Week
	var failed error
	if cfg.Kind == "" {
		w = rules(facts, now.UnixMilli())
	} else if failed = cfg.ask(ctx, weekPrompt, facts, weekSchema(), &w); failed != nil {
		w = rules(facts, now.UnixMilli())
	} else {
		w.tidy(now.UnixMilli())
	}
	if err := s.keep(ctx, what, now, w, keepWeek); err != nil {
		return err
	}
	s.mu.Lock()
	s.weeks = append([]Week{w}, s.weeks[:min(len(s.weeks), keepWeek-1)]...)
	s.mu.Unlock()
	if tell {
		level := events.Info
		if w.bad() {
			level = events.Warn
		}
		s.rec.Record(level, source, w.Title)
	}
	return failed
}

func (s *Service) keep(ctx context.Context, what string, at time.Time, v any, most int) error {
	b, err := json.Marshal(v)
	if err == nil {
		_, err = s.db.ExecContext(ctx, `INSERT INTO advice (at, kind, data) VALUES ($1, $2, $3)`, at, what, string(b))
	}
	if err == nil {
		_, err = s.db.ExecContext(ctx, `DELETE FROM advice WHERE kind = $1 AND at < (SELECT min(at) FROM (SELECT at FROM advice WHERE kind = $1 ORDER BY at DESC LIMIT $2) x)`, what, most)
	}
	if err != nil {
		slog.Error("save advice", "err", err)
		return errors.New("The database isn't available right now. Try again later.")
	}
	return nil
}

/* —— API —— */

func (s *Service) view(lang string) any {
	s.mu.Lock()
	cfg, clean, weeks := s.cfg, s.clean, append([]Week{}, s.weeks...)
	busy, errs := map[string]bool{}, map[string]string{}
	for k := range s.busy {
		busy[k] = true
	}
	for k, e := range s.errs {
		errs[k] = i18n.T(lang, e)
	}
	s.mu.Unlock()
	cfg.Saved, cfg.Key = cfg.Key != "", "" // the key goes in but never comes out
	return map[string]any{"config": cfg, "busy": busy, "errors": errs, "clean": clean.current(s.room.Now).in(lang), "weeks": weeksIn(lang, weeks)}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/advisor", func(w http.ResponseWriter, r *http.Request) { httpx.Big(w, r, s.view(i18n.Lang(r))) })
	mux.HandleFunc("PUT /api/v1/advisor", s.save)
	mux.HandleFunc("DELETE /api/v1/advisor", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		weekly := s.cfg.Weekly
		s.mu.Unlock()
		s.put(w, r, Config{Weekly: weekly}) // after disconnecting the AI, the report is still written by rules
	})
	mux.HandleFunc("POST /api/v1/advisor/models", func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.read(w, r)
		if !ok {
			return
		}
		list, err := c.models(r.Context())
		if err != nil {
			httpx.Fail(w, http.StatusBadGateway, err.Error())
			return
		}
		httpx.JSON(w, list)
	})
	mux.HandleFunc("POST /api/v1/advisor/{what}", func(w http.ResponseWriter, r *http.Request) {
		what := r.PathValue("what")
		if what != "clean" && what != "week" {
			http.NotFound(w, r)
			return
		}
		if s.claim(what) {
			go s.work(s.ctx, what, false)
		}
		httpx.JSON(w, struct{}{})
	})
}

// read keeps the old key if none is given, but not when the service changed, so it is not sent elsewhere.
func (s *Service) read(w http.ResponseWriter, r *http.Request) (c Config, ok bool) {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&c); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return c, false
	}
	s.mu.Lock()
	old := s.cfg
	s.mu.Unlock()
	if c.Key == "" && c.Kind == old.Kind && c.base() == old.base() {
		c.Key = old.Key
	}
	if c.Kind == "" { // the weekly report can be switched even without an AI
		return Config{Weekly: c.Weekly}, true
	}
	if err := c.check(); err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return c, false
	}
	return c, true
}

func (s *Service) save(w http.ResponseWriter, r *http.Request) {
	c, ok := s.read(w, r)
	if !ok {
		return
	}
	if c.Kind != "" && c.Model == "" {
		httpx.Fail(w, http.StatusBadRequest, "Choose a model")
		return
	}
	s.put(w, r, c)
}

func (s *Service) put(w http.ResponseWriter, r *http.Request, c Config) {
	s.saving.Lock()
	defer s.saving.Unlock()
	c.Saved = false
	c.Lang = i18n.Lang(r) // the AI writes in the language of the person who saved
	if err := s.store.Save(r.Context(), key, c); err != nil {
		slog.Error("save advisor", "err", err)
		httpx.Fail(w, http.StatusServiceUnavailable, "The database isn't available right now. Try again later.")
		return
	}
	s.mu.Lock()
	fresh := s.cfg.Kind == "" && c.Kind != ""
	s.cfg = c
	clear(s.errs)
	s.mu.Unlock()
	if fresh { // just connected; produce the first one right away
		clean, week := s.claim("clean"), s.claim("week")
		go s.both(s.ctx, clean, week, false)
	}
	httpx.JSON(w, s.view(c.Lang))
}
