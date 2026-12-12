package advisor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"yesnas/internal/space"
)

func TestClaude(t *testing.T) {
	var got map[string]any
	var head http.Header
	stop := "end_turn"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		head = r.Header
		if r.URL.Path == "/models" {
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-haiku-5-5"},{"id":"claude-opus-5-5"}]}`))
			return
		}
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"stop_reason": stop, "content": []any{
			map[string]any{"type": "thinking", "thinking": ""},
			map[string]any{"type": "text", "text": `{"summary":"ok","items":[]}`},
		}})
	}))
	defer srv.Close()
	old := claudeURL
	claudeURL = srv.URL
	defer func() { claudeURL = old }()
	c := Config{Kind: "claude", Key: "k", Model: claudeBest}
	list, err := c.models(context.Background())
	if err != nil || list[0] != claudeBest || len(list) != 2 {
		t.Fatal(list, err)
	}
	var a cleanReply
	if err := c.ask(context.Background(), "s", 1, cleanSchema(), &a); err != nil || a.Summary != "ok" {
		t.Fatal(a, err)
	}
	if head.Get("x-api-key") != "k" || head.Get("anthropic-version") != claudeVersion || got["fallbacks"] != "default" || head.Get("anthropic-beta") == "" {
		t.Fatal(head, got)
	}
	c.Model = "claude-haiku-5-5"
	if err := c.ask(context.Background(), "s", 1, cleanSchema(), &a); err != nil || got["fallbacks"] != nil || head.Get("anthropic-beta") != "" {
		t.Fatal(err, got)
	}
	stop = "refusal"
	if c.ask(context.Background(), "s", 1, cleanSchema(), &a) == nil {
		t.Fatal("refusal")
	}
}

func TestSettle(t *testing.T) {
	root := t.TempDir()
	dir := func(n string) string { return filepath.Join(root, n) }
	for _, n := range []string{"cache", "a", "b"} {
		if err := os.WriteFile(dir(n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all := []space.Item{
		{ID: "d1", Kind: "dir", Path: dir("cache"), Bytes: 100},
		{ID: "d2", Kind: "dir", Path: dir("cache/in"), Bytes: 60},
		{ID: "d3", Kind: "dir", Path: dir("app"), Bytes: 500, Used: true},
		{ID: "d4", Kind: "dupes", Paths: []string{dir("a"), dir("b"), dir("gone")}, Bytes: 40},
		{ID: "t5", Kind: "trash", Bytes: 7},
	}
	var in cleanReply
	if err := json.Unmarshal([]byte(`{"summary":"x","items":[{"ids":["t5"],"name":"Trash"},{"ids":["d1","d2","d1","d9"],"name":"Cache","safe":true},{"ids":["d3"],"name":"Apps"},{"ids":["d4"],"name":"Duplicates"}]}`), &in); err != nil {
		t.Fatal(err)
	}
	c := settle(in, all, 1).current(func(string) int64 { return 50e6 })
	if len(c.Items) != 3 || c.Items[0].Bytes != 50e6 || c.Items[1].Bytes != 100 || len(c.Items[1].Refs) != 1 || c.Items[2].Bytes != 20 {
		t.Fatalf("%+v", c.Items)
	}
}

func TestDue(t *testing.T) {
	for now, want := range map[string]string{
		"2026-12-07T08:59:00Z": "2026-11-30T09:00:00Z",
		"2026-12-07T09:00:00Z": "2026-12-07T09:00:00Z",
		"2026-12-13T23:00:00Z": "2026-12-07T09:00:00Z",
	} {
		n, _ := time.Parse(time.RFC3339, now)
		if got := due(n).Format(time.RFC3339); got != want {
			t.Errorf("%s: %s", now, got)
		}
	}
}

func TestHide(t *testing.T) {
	if got := hide("a signed in from 8.8.8.8, 192.168.1.2 and 2001:db8::1, at 12:30:05, version 1.2.3"); got != "a signed in from internet address, LAN address and internet address, at 12:30:05, version 1.2.3" {
		t.Fatal(got)
	}
}

func TestCheck(t *testing.T) {
	for u, ok := range map[string]bool{"http://192.168.1.5:11434/v1": true, "http://api.example.com/v1": false, "https://api.example.com/v1": true, "ftp://x": false, "": false} {
		if err := (Config{Kind: "openai", URL: u}).check(); (err == nil) != ok {
			t.Errorf("%s: %v", u, err)
		}
	}
}

// Free services: no model list, they say they are too busy, and they don't support a specified format.
func TestFree(t *testing.T) {
	old := waits
	waits = []time.Duration{0}
	defer func() { waits = old }()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			http.NotFound(w, r)
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch n++; {
		case n == 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case in["response_format"] != nil:
			w.WriteHeader(http.StatusBadRequest)
		default:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"summary\":\"ok\",\"items\":[]}"}}]}`))
		}
	}))
	defer srv.Close()
	c := Config{Kind: "openai", URL: srv.URL, Model: "glm"}
	if list, err := c.models(context.Background()); err != nil || len(list) != 1 || list[0] != "glm" {
		t.Fatal(list, err)
	}
	var a cleanReply
	if err := c.ask(context.Background(), "s", 1, cleanSchema(), &a); err != nil || n != 3 {
		t.Fatal(err, n)
	}
	if got := describe(400, []byte(`[{"error":{"message":"Please pass a valid API key"}}]`)).Error(); got != "Wrong key" {
		t.Fatal(got)
	}
}
