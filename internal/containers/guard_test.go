package containers

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"yesnas/internal/events"
)

type quiet struct{}

func (quiet) Publish(string, any)                 {}
func (quiet) Watched() bool                       { return false }
func (quiet) Record(events.Level, string, string) {}

// The system's own database can't be deleted or modified from the web page. Use a fake Docker; any modification request counts as a failure.
func TestGuardsOwnDatabase(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Errorf("reached docker: %s %s", r.Method, r.URL.Path)
			}
			w.WriteHeader(http.StatusInternalServerError)
		}))
	}()
	defer l.Close()
	list := []Container{{ID: "abc", Name: "yesnas-postgres", Project: self}}
	for _, c := range []struct{ method, path, body string }{
		{"DELETE", "/api/v1/containers/abc", ""},
		{"PUT", "/api/v1/containers/abc", "{}"},
		{"POST", "/api/v1/containers/abc/update", "{}"},
		{"POST", "/api/v1/containers/abc/perms", `{"dirs":["/etc"]}`},
		{"DELETE", "/api/v1/projects/yesnas", ""},
		{"PUT", "/api/v1/projects/yesnas", `{"yaml":"services: {a: {image: x}}"}`},
		{"GET", "/api/v1/projects/yesnas/file", ""},
		{"POST", "/api/v1/docker/volumes/remove", `{"names":["yesnas_data"]}`},
		{"POST", "/api/v1/docker/volumes/remove", `{"names":["../containers/abc"]}`},
	} {
		s := &Service{docker: NewDocker(sock), pub: quiet{}, rec: quiet{}, deploys: map[string]Deploy{}, root: t.TempDir()}
		s.prefs.Store(&Prefs{})
		s.current.Store(&list)
		mux := http.NewServeMux()
		s.manageRoutes(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), c.method, c.path, strings.NewReader(c.body)))
		if w.Code != http.StatusConflict {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
}
