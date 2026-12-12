package containers

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

type noStore struct{}

func (noStore) Load(context.Context, string, any) error { return nil }
func (noStore) Save(context.Context, string, any) error { return nil }

func TestRetext(t *testing.T) {
	in := "a: /d/app/x\nb: /d/app2/x\nc: \"/d/app\"\nd: /d/app"
	if got := retext(in, "/d/app", "/n/app"); got != "a: /n/app/x\nb: /d/app2/x\nc: \"/n/app\"\nd: /n/app" {
		t.Error(got)
	}
	conf := object{"HostConfig": object{"Binds": []string{"/d/app/c:/c:ro", "/d/app2:/x", "vol:/v"}, "Mounts": []any{object{"Type": "bind", "Source": "/d/app", "Target": "/t"}}}}
	rebind(conf, "/d/app", "/n/app")
	h := conf["HostConfig"].(object)
	if !slices.Equal(h["Binds"].([]string), []string{"/n/app/c:/c:ro", "/d/app2:/x", "vol:/v"}) || h["Mounts"].([]any)[0].(object)["Source"] != "/n/app" {
		t.Error(h)
	}
}

// fakeDocker has just one container, which can be stopped, renamed, created, started and deleted.
type fakeDocker struct {
	sync.Mutex
	list map[string]object
	log  []string
	fail bool // the new container fails to start
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	path := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if r.Method != http.MethodGet {
		f.log = append(f.log, r.Method+" "+r.URL.Path)
	}
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.URL.Path == "/containers/json":
		ids := []object{}
		for id := range f.list {
			ids = append(ids, object{"ID": id})
		}
		reply(ids)
	case r.URL.Path == "/containers/create":
		var c object
		_ = json.NewDecoder(r.Body).Decode(&c)
		f.add("new", r.URL.Query().Get("name"), texts(c["HostConfig"].(object)["Binds"])[0], "created")
		reply(object{"ID": "new"})
	case path[0] == "images":
		w.WriteHeader(http.StatusNotFound)
	case len(path) < 2 || f.list[path[1]] == nil:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodDelete:
		delete(f.list, path[1])
	default:
		c := f.list[path[1]]
		switch path[2] {
		case "json":
			reply(c)
		case "rename":
			c["Name"] = "/" + r.URL.Query().Get("name")
		case "stop":
			c["State"] = object{"Status": "exited"}
		case "start":
			c["State"] = object{"Status": "running"}
			if f.fail && path[1] == "new" {
				c["State"] = object{"Status": "exited", "ExitCode": 1}
			}
		}
	}
}

func (f *fakeDocker) add(id, name, bind, status string) {
	src, dst, _ := strings.Cut(bind, ":")
	f.list[id] = object{"ID": id, "Name": "/" + name, "Image": "i", "Config": object{"Image": "x"}, "State": object{"Status": status},
		"HostConfig": object{"Binds": []string{bind}, "RestartPolicy": object{"Name": "always"}}, "NetworkSettings": object{"Networks": object{"bridge": object{}}},
		"Mounts": []object{{"Type": "bind", "Source": src, "Destination": dst, "RW": true}}}
}

func TestMove(t *testing.T) {
	for _, fault := range []string{"", "copy", "start"} {
		tmp := t.TempDir()
		from, to := tmp+"/old", tmp+"/new"
		for _, d := range []string{from + "/app/data", from + "/left", from + "/taken", to + "/taken"} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(d+"/f", []byte("1"), 0o600)
		}
		f := &fakeDocker{list: map[string]object{}, fail: fault == "start"}
		f.add("a", "app", from+"/app/data:/data", "running")
		sock := filepath.Join(tmp, "s")
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = http.Serve(l, f) }()
		s := &Service{docker: NewDocker(sock), pub: quiet{}, rec: quiet{}, store: noStore{}, deploys: map[string]Deploy{}, root: from}
		s.prefs.Store(&Prefs{Dir: to})
		s.copyDir = func(_ context.Context, a, b string) error {
			if f.list["a"]["State"].(object)["Status"] != "exited" || s.prefs.Load().Moving == nil {
				t.Error("not stopped before copying")
			}
			if fault == "copy" {
				_ = os.MkdirAll(b+"/half", 0o755)
				return errors.New("broken")
			}
			return exec.Command("cp", "-a", a, b).Run()
		}
		s.reload(t.Context())
		list := s.movables(to, *s.current.Load(), nil)
		if len(list) != 3 || list[0].Reason != "" || list[0].single == nil || list[1].Reason != "" || list[2].Reason == "" {
			t.Fatal(list)
		}
		err = s.moveOne(t.Context(), list[0], to+"/app")
		_, gone := os.Stat(from + "/app/data/f")
		_, here := os.Stat(to + "/app")
		if fault == "" {
			if err != nil || gone == nil || here != nil || f.list["a"] != nil || f.list["new"]["Mounts"].([]object)[0]["Source"] != to+"/app/data" {
				t.Error(err, gone, here, f.log)
			}
		} else if err == nil || gone != nil || here == nil || f.list["new"] != nil || f.list["a"]["Name"] != "/app" || f.list["a"]["State"].(object)["Status"] != "running" {
			t.Error(fault, err, gone, here, f.list["a"], f.log)
		}
		if s.prefs.Load().Moving != nil {
			t.Error("Moving not cleared")
		}
		if fault == "" { // a folder with no containers; then pretend a restart happened halfway through the move
			s.copyDir = func(_ context.Context, a, b string) error { return exec.Command("cp", "-a", a, b).Run() }
			if err := s.moveOne(t.Context(), list[1], to+"/left"); err != nil {
				t.Error(err)
			}
			_ = os.MkdirAll(to+"/half", 0o755)
			s.prefs.Store(&Prefs{Dir: to, Moving: &Moving{From: from, To: to + "/half", Up: []string{"new"}}})
			f.list["new"]["State"] = object{"Status": "exited"}
			s.recover(t.Context())
			if _, err := os.Stat(to + "/half"); err == nil || f.list["new"]["State"].(object)["Status"] != "running" || s.prefs.Load().Moving != nil {
				t.Error("not restored")
			}
		}
		l.Close()
	}
}
