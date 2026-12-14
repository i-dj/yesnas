package events

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type prefs map[string][]byte

func (p prefs) Load(_ context.Context, key string, v any) error {
	if b, ok := p[key]; ok {
		return json.Unmarshal(b, v)
	}
	return nil
}

func (p prefs) Save(_ context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	p[key] = b
	return err
}

func TestKeep(t *testing.T) {
	s := New(nil, nil)
	s.Prefs = prefs{keepKey: []byte("12")} // not a choice: falls back to the default
	s.loadKeep(t.Context())
	if s.keep.Load() != keepDays {
		t.Fatalf("keep = %d", s.keep.Load())
	}
	mux := http.NewServeMux()
	s.keepRoutes(mux)
	post := func(body string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/events/retention", strings.NewReader(body)))
		return w.Code
	}
	if code := post(`{"days":12}`); code != http.StatusBadRequest {
		t.Fatalf("12 days: %d", code)
	}
	if code := post(`{"days":7}`); code != http.StatusOK || s.keep.Load() != 7 {
		t.Fatalf("7 days: %d, keep %d", code, s.keep.Load())
	}
	select {
	case <-s.prune:
	default:
		t.Fatal("shortening did not prune")
	}
	s.loadKeep(t.Context()) // saved value survives a restart
	if s.keep.Load() != 7 {
		t.Fatalf("after reload keep = %d", s.keep.Load())
	}
}
