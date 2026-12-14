package events

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

/* —— actor —— */

// Who sent the request being handled, recorded per goroutine; events recorded directly in the request carry the actor.
// Background tasks and goroutines started separately inside a request do not count; better to leave it out than get it wrong.
var acting sync.Map

// Acting is called before handling a logged-in request; the function it returns is called after handling.
func Acting(name string) func() {
	id := goid()
	acting.Store(id, name)
	return func() { acting.Delete(id) }
}

// Actor is who sent the request being handled; empty for background work.
func Actor() string { return actor() }

func actor() string {
	if v, ok := acting.Load(goid()); ok {
		return v.(string)
	}
	return ""
}

// goid is the current goroutine's number, read from the first line of the stack, "goroutine 123 ["
func goid() uint64 {
	var buf [32]byte
	b := buf[:runtime.Stack(buf[:], false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); i > 0 {
		b = b[:i]
	}
	n, _ := strconv.ParseUint(string(b), 10, 64)
	return n
}

/* —— mute —— */

const muteKey = "events.mute"

// Prefs stores mute rules
type Prefs interface {
	Load(ctx context.Context, key string, v any) error
	Save(ctx context.Context, key string, v any) error
}

// Mute is a mute rule: events from the same source that are identical except for numbers are no longer recorded
type Mute struct {
	Source string `json:"source"`
	Shape  string `json:"shape"`
}

var digits = regexp.MustCompile(`[0-9]+`)

// shape replaces numbers with #, so different IPs, ports and counts count as the same kind; the database uses the same rule
func shape(msg string) string { return digits.ReplaceAllString(msg, "#") }

type mutes struct {
	mu   sync.RWMutex
	list []Mute
}

func (m *mutes) has(source, msg string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.list) == 0 {
		return false
	}
	s := shape(msg)
	for _, x := range m.list {
		if x.Source == source && x.Shape == s {
			return true
		}
	}
	return false
}

func (s *Service) loadMutes(ctx context.Context) {
	if s.Prefs == nil {
		return
	}
	var list []Mute
	if err := s.Prefs.Load(ctx, muteKey, &list); err != nil {
		slog.Warn("load mutes", "err", err)
	}
	if english(list) {
		if err := s.Prefs.Save(ctx, muteKey, list); err != nil {
			slog.Warn("save mutes", "err", err)
		}
	}
	s.muted.mu.Lock()
	s.muted.list = list
	s.muted.mu.Unlock()
}

// english turns rules that older versions stored in Chinese into English, the language events are now recorded in
func english(list []Mute) (changed bool) {
	for i, m := range list {
		src, msg := Back(m.Source), Back(strings.ReplaceAll(m.Shape, "#", "0"))
		if src == m.Source && !i18n.HasHan(m.Shape) || i18n.HasHan(msg) {
			continue
		}
		list[i], changed = Mute{Source: src, Shape: shape(msg)}, true
	}
	return changed
}

func (s *Service) saveMutes(ctx context.Context, list []Mute) error {
	s.muted.mu.Lock()
	s.muted.list = list
	s.muted.mu.Unlock()
	if s.Prefs == nil {
		return nil
	}
	return s.Prefs.Save(ctx, muteKey, list)
}

func (s *Service) muteRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/events/mutes", func(w http.ResponseWriter, r *http.Request) {
		s.muted.mu.RLock()
		list := append([]Mute{}, s.muted.list...)
		s.muted.mu.RUnlock()
		httpx.JSON(w, mutesIn(i18n.Lang(r), list))
	})
	// mute one kind of event, and delete the already-recorded ones of that kind too
	mux.HandleFunc("POST /api/v1/events/mutes", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Source, Msg string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&q) != nil || q.Source == "" || q.Msg == "" {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		lang := i18n.Lang(r)
		q.Source, q.Msg = s.original(r.Context(), lang, q.Source, q.Msg)
		m := Mute{q.Source, shape(q.Msg)}
		s.muted.mu.RLock()
		list := append([]Mute{}, s.muted.list...)
		s.muted.mu.RUnlock()
		for _, x := range list {
			if x == m {
				httpx.JSON(w, mutesIn(lang, list))
				return
			}
		}
		list = append(list, m)
		if err := s.saveMutes(r.Context(), list); err != nil {
			fail(w, "save mutes", err)
			return
		}
		if err := s.store.DeleteShape(r.Context(), m.Source, m.Shape); err != nil {
			slog.Warn("delete muted", "err", err)
		}
		s.Record(Info, "System", "Stopped logging one kind of entry and deleted the ones already logged")
		s.refresh <- struct{}{}
		httpx.JSON(w, mutesIn(lang, list))
	})
	mux.HandleFunc("DELETE /api/v1/events/mutes", func(w http.ResponseWriter, r *http.Request) {
		var m Mute
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&m) != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		lang := i18n.Lang(r)
		s.muted.mu.RLock()
		var list []Mute
		for _, x := range s.muted.list {
			// the web page shows translated text, so match the translated form too
			if x != m && (lang != i18n.Zh || mutesIn(lang, []Mute{x})[0] != m) {
				list = append(list, x)
			}
		}
		s.muted.mu.RUnlock()
		if err := s.saveMutes(r.Context(), list); err != nil {
			fail(w, "save mutes", err)
			return
		}
		s.Record(Info, "System", "Started logging one kind of entry again")
		httpx.JSON(w, mutesIn(lang, append([]Mute{}, list...)))
	})
}

// mutesIn translates the mute rules into lang for the web page
func mutesIn(lang string, list []Mute) []Mute {
	if lang != i18n.Zh {
		return list
	}
	out := make([]Mute, len(list))
	for i, m := range list {
		out[i] = Mute{i18n.T(lang, m.Source), shapeIn(lang, m.Shape)}
	}
	return out
}

// DeleteShape deletes one kind of event
func (s *Store) DeleteShape(ctx context.Context, source, shape string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE source = $1 AND regexp_replace(message, '[0-9]+', '#', 'g') = $2`, source, shape)
	return err
}
