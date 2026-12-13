// Package events records system events: container start and stop, remote logins, low-space alerts, and so on.
package events

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

const (
	topic     = "events"
	recentN   = 20
	maxLimit  = 200
	retention = 53 * 7 * 24 * time.Hour // the chart on the log page shows at most 53 weeks
)

type Level string

const (
	Info  Level = "info"
	OK    Level = "ok"
	Warn  Level = "warn"
	Error Level = "error"
)

type Event struct {
	ID      int64  `json:"id"`
	T       int64  `json:"t"` // Unix milliseconds
	Level   Level  `json:"level"`
	Source  string `json:"source"`
	Message string `json:"msg"`
	Hint    string `json:"hint,omitempty"`  // cause and how to handle it
	Actor   string `json:"actor,omitempty"` // who did it; empty if the system did it itself
}

/* —— storage —— */

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) Add(ctx context.Context, e *Event) error {
	return s.db.QueryRowContext(ctx,
		`INSERT INTO events (at, level, source, message, hint, actor) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		time.UnixMilli(e.T), e.Level, e.Source, e.Message, e.Hint, e.Actor).Scan(&e.ID)
}

// List returns events matching the filter that are before "before", newest first; a "before" of 0 starts from the newest.
func (s *Store) List(ctx context.Context, f Filter, before int64, limit int) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, at, level, source, message, hint, actor`+where+`
		AND ($7::bigint = 0 OR id < $7) ORDER BY id DESC LIMIT $8`, f.args(before, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var at time.Time
		if err := rows.Scan(&e.ID, &at, &e.Level, &e.Source, &e.Message, &e.Hint, &e.Actor); err != nil {
			return nil, err
		}
		e.T = at.UnixMilli()
		out = append(out, e)
	}
	return out, rows.Err()
}

// First is the time msg first appeared, in milliseconds; only those after the last end are considered, and it is 0 if there are none.
func (s *Store) First(ctx context.Context, msg, end string) (int64, error) {
	var at sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		SELECT min(at) FROM events WHERE message = $1
		AND at > coalesce((SELECT max(at) FROM events WHERE message = $2), '-infinity')`, msg, end).Scan(&at)
	if err != nil || !at.Valid {
		return 0, err
	}
	return at.Time.UnixMilli(), nil
}

func (s *Store) Clear(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM events`)
	return err
}

func (s *Store) Prune(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE at < $1`, before)
	return err
}

/* —— service —— */

type Publisher interface{ Publish(topic string, v any) }

type Service struct {
	store *Store
	pub   Publisher
	queue chan Event
	clear chan chan error
	// Listen receives every event, used to push notifications; set it before Run, and it must not block
	Listen func(Event)
	// Explain adds a cause and how to handle it to a problem event; it may ask an AI, so it is slow
	Explain func(ctx context.Context, e Event) string
	// Prefs stores mute rules; set it before Run
	Prefs Prefs

	muted   mutes
	refresh chan struct{}
}

func New(s *Store, p Publisher) *Service {
	return &Service{store: s, pub: p, queue: make(chan Event, 256), clear: make(chan chan error), refresh: make(chan struct{}, 1)}
}

// Record records an event without waiting for the database.
func (s *Service) Record(level Level, source, msg string) {
	s.RecordAt(time.Now().UnixMilli(), level, source, msg)
}

// RecordAt is like Record, for things learned later; t is the time it happened, in milliseconds.
func (s *Service) RecordAt(t int64, level Level, source, msg string) {
	s.record(t, level, source, msg, "")
}

// RecordNote is like Record, with details shown under the message, one per line; for a problem the cause found comes first.
func (s *Service) RecordNote(level Level, source, msg, note string) {
	s.record(time.Now().UnixMilli(), level, source, msg, note)
}

func (s *Service) record(t int64, level Level, source, msg, note string) {
	if s.muted.has(source, msg) {
		return
	}
	e := Event{T: t, Level: level, Source: source, Message: msg, Hint: note, Actor: actor()}
	if s.Explain == nil || level != Warn && level != Error {
		s.emit(e)
		return
	}
	// Record and push only after finding the cause, so the notification can say directly what to do
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if why := s.Explain(ctx, e); why != "" {
			e.Hint = strings.TrimSpace(why + "\n" + note)
		}
		s.emit(e)
	}()
}

func (s *Service) emit(e Event) {
	if s.Listen != nil {
		s.Listen(e)
	}
	select {
	case s.queue <- e:
	default:
		slog.Warn("event dropped", "msg", e.Message)
	}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit <= 0 {
			limit = recentN
		}
		lang := i18n.Lang(r)
		f := parseFilter(q)
		f.Source = s.sourceFor(r.Context(), lang, f.Source)
		list, err := s.store.List(r.Context(), f, max(before, 0), min(limit, maxLimit))
		if err != nil {
			fail(w, "list events", err)
			return
		}
		total, err := s.store.Count(r.Context(), f)
		if err != nil {
			fail(w, "count events", err)
			return
		}
		httpx.Big(w, r, map[string]any{"list": localize(list, lang), "total": total})
	})
	s.muteRoutes(mux)
	mux.HandleFunc("GET /api/v1/events/stats", s.stats)
	mux.HandleFunc("GET /api/v1/events/export", s.export)
	mux.HandleFunc("DELETE /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		done := make(chan error, 1)
		select {
		case s.clear <- done:
		case <-r.Context().Done():
			return
		}
		if err := <-done; err != nil {
			slog.Error("clear events", "err", err)
			httpx.Fail(w, http.StatusInternalServerError, "Couldn't clear the logs")
			return
		}
		s.Record(Info, "System", "Logs cleared")
		httpx.JSON(w, struct{}{})
	})
}

func (s *Service) Run(ctx context.Context) error {
	s.loadMutes(ctx)
	recent, err := s.store.List(ctx, Filter{}, 0, recentN)
	if err != nil {
		slog.Warn("load events", "err", err)
	}
	s.pub.Publish(topic, List(recent))

	var wg sync.WaitGroup
	wg.Go(func() { watchLogins(ctx, s.Record) })
	defer wg.Wait()

	clean := func(now time.Time) {
		if err := s.store.Prune(ctx, now.Add(-retention)); err != nil {
			slog.Error("prune events", "err", err)
		}
	}
	clean(time.Now())
	prune := time.NewTicker(24 * time.Hour)
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-prune.C:
			clean(now)
		case <-s.refresh: // some were deleted after muting; resend the recent ones
			if list, err := s.store.List(ctx, Filter{}, 0, recentN); err == nil {
				recent = list
				s.pub.Publish(topic, List(recent))
			}
		case done := <-s.clear:
			err := s.store.Clear(ctx)
			if err == nil {
				recent = []Event{}
				s.pub.Publish(topic, List(recent))
			}
			done <- err
		case e := <-s.queue:
			if err := s.store.Add(ctx, &e); err != nil {
				slog.Error("save event", "err", err)
				continue
			}
			recent = append([]Event{e}, recent[:min(len(recent), recentN-1)]...)
			s.pub.Publish(topic, List(recent))
		}
	}
}
