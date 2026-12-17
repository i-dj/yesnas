package containers

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yesnas/internal/admin"
	"yesnas/internal/storage"
)

type quietTasks struct{ errs chan error }

func (quietTasks) Begin(string, string, string) func(error) { return func(error) {} }
func (quietTasks) BeginProgress(string, string, string) (func(float64), func(error)) {
	return func(float64) {}, func(error) {}
}
func (q quietTasks) BeginReport(string, string, string) (int64, func(float64, string), func(error)) {
	return 1, func(float64, string) {}, func(err error) { q.errs <- err }
}

func TestMovedTo(t *testing.T) {
	for _, x := range []struct {
		daemon, dir string
		err         error
		want        bool
	}{
		{`{"data-root":"/mnt/a/docker/.engine/docker"}`, "/mnt/a/docker", nil, true},
		{`{"data-root":"/mnt/b/docker/.engine/docker"}`, "/mnt/a/docker", nil, false},
		{`{"data-root":"/mnt/b/docker/.engine/docker"}`, "", nil, false},
		{`{}`, "", nil, true},
		{`{}`, "/mnt/a/docker", nil, false},
		{``, "", os.ErrNotExist, true},
		{`broken`, "", nil, false},
	} {
		if got := movedTo([]byte(x.daemon), x.err, x.dir); got != x.want {
			t.Errorf("%+v: %v", x, got)
		}
	}
}

// The helper undoes the move: the folder stays as it was and the reason gets to the task list.
func TestShiftFails(t *testing.T) {
	asked := 0
	sock := filepath.Join(t.TempDir(), "h.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		p := admin.EngineProgress{Busy: true, Step: "Copying. Apps keep running", Pct: 10}
		switch {
		case r.URL.Path == "/docker/move":
			var in struct{ Root string }
			if _ = json.NewDecoder(r.Body).Decode(&in); in.Root != "/x/docker/.engine" {
				t.Errorf("root %q", in.Root)
			}
		case asked > 1:
			p = admin.EngineProgress{Error: "it broke"}
		}
		_ = json.NewEncoder(w).Encode(p)
	}))
	srv.Listener = l
	srv.Start()
	defer srv.Close()
	old := storage.HelperSocket
	storage.HelperSocket = sock
	defer func() { storage.HelperSocket = old }()

	tasks := quietTasks{make(chan error, 1)}
	s := &Service{docker: NewDocker(filepath.Join(t.TempDir(), "none")), pub: quiet{}, rec: quiet{}, tasks: tasks, store: noStore{}, deploys: map[string]Deploy{}, root: t.TempDir()}
	s.prefs.Store(&Prefs{Dir: "/before"})
	s.moving.Lock()
	done := make(chan struct{})
	if err := s.shift(t.Context(), "/x/docker", func() { s.moving.Unlock(); close(done) }); err != nil {
		t.Fatal(err)
	}
	if err := <-tasks.errs; err == nil || !strings.Contains(err.Error(), "it broke") {
		t.Fatal(err)
	}
	<-done
	if p := s.prefs.Load(); p.Dir != "/before" || p.Shift != nil || s.shifting.Load() != nil || !s.moving.TryLock() {
		t.Fatalf("%+v", p)
	}
}
