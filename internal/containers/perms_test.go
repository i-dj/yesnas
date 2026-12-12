package containers

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRunsAs(t *testing.T) {
	passwd := func() (string, error) { return "root:x:0:0::/:\nnode:x:1001:1002::/:\nbad:x:a:b::/:", nil }
	for in, want := range map[string]string{"": "0", "root": "0", "0:0": "0:0", "1000": "1000", "1000:82": "1000:82", "node": "1001:1002", "node:5": "1001:5", "node:node": "1001:1002", "bad": "!", "none": "!"} {
		o, err := runsAs(in, passwd)
		if got := o.String(); (err != nil) != (want == "!") || err == nil && got != want {
			t.Errorf("%q: %s %v", in, got, err)
		}
	}
	if _, err := runsAs("node", func() (string, error) { return "", errors.New("x") }); err == nil {
		t.Error("no passwd")
	}
}

func TestAllows(t *testing.T) {
	dir := t.TempDir()
	me, group := os.Getuid(), os.Getgid()
	for _, x := range []struct {
		mode os.FileMode
		o    owner
		want bool
	}{
		{0o700, owner{me, -1}, true}, {0o755, owner{me + 1, -1}, false}, {0o757, owner{me + 1, -1}, true},
		{0o757, owner{me + 1, group}, false}, // the same group doesn't count as others
		{0o775, owner{me + 1, group}, true}, {0o077, owner{me, group}, false},
	} {
		_ = os.Chmod(dir, x.mode) //nolint:gosec // permissions for testing
		st, _ := os.Stat(dir)
		if got := allows(st, x.o); got != x.want {
			t.Errorf("%o %v: %v", x.mode, x.o, got)
		}
	}
	_ = os.Chmod(dir, 0o700) //nolint:gosec // permissions for testing
}

// Walk through with a fake Docker: only the app's own folder is changed; ones used by other apps, in storage pools, and links are left alone.
func TestFixPerms(t *testing.T) {
	root, pool := t.TempDir(), t.TempDir()
	for _, d := range []string{"/app/data", "/app/shared", "/other/data"} {
		_ = os.MkdirAll(root+d, 0o755)
	}
	_ = os.Symlink(pool, root+"/app/link")
	var made []string
	var restarted bool
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch p := r.URL.Path; {
			case p == "/containers/abc/json":
				_, _ = io.WriteString(w, `{"Id":"abc","Name":"/app","State":{"Status":"restarting","ExitCode":1},"Config":{"Tty":true,"User":"app"},"HostConfig":{}}`)
			case p == "/containers/abc/logs":
				_, _ = io.WriteString(w, "2026-01-01T00:00:00Z open /data/x: permission denied\n")
			case p == "/containers/abc/archive":
				tw := tar.NewWriter(w)
				text := "app:x:64321:64322::/:"
				_ = tw.WriteHeader(&tar.Header{Name: "passwd", Mode: 0o644, Size: int64(len(text))})
				_, _ = io.WriteString(tw, text)
				_ = tw.Close()
			case p == "/containers/abc/restart":
				restarted = true
			case p == "/containers/create":
				var in struct {
					Cmd        []string
					HostConfig struct{ Binds []string }
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				made = append(made, strings.Join(append(in.HostConfig.Binds, in.Cmd...), " "))
				_, _ = io.WriteString(w, `{"Id":"tmp"}`)
			case p == "/containers/tmp/wait":
				_, _ = io.WriteString(w, `{"StatusCode":0}`)
			case strings.HasPrefix(p, "/containers/tmp"):
			default:
				t.Errorf("unexpected %s %s", r.Method, p)
			}
		}))
	}()
	bind := func(src string) Mount { return Mount{Type: "bind", Source: src, Target: "/x"} }
	list := []Container{
		{ID: "abc", Name: "app", Mounts: []Mount{bind(root + "/app/data"), bind(root + "/app/shared"), bind(root + "/app/link"), bind(root + "/app"), bind(pool), bind(root + "/other/data"), {Type: "bind", Source: root + "/other/data", RO: true}}},
		{ID: "two", Name: "two", Mounts: []Mount{bind(root + "/app/shared/in")}},
		{ID: "db", Project: self, ImageID: "img"},
	}
	s := &Service{docker: NewDocker(sock), pub: quiet{}, rec: quiet{}, root: root}
	s.prefs.Store(&Prefs{})
	s.current.Store(&list)
	tr, err := s.diagnose(t.Context(), "abc")
	if want := []string{root + "/app/data"}; err != nil || !slices.Equal(tr.Dirs, want) {
		t.Fatalf("%+v %v", tr, err)
	}
	if err := s.fixPerms(t.Context(), list[0], []string{pool}); err == nil || len(made) > 0 || restarted {
		t.Fatal("accepted a folder of its own choice")
	}
	if err := s.fixPerms(t.Context(), list[0], tr.Dirs); err != nil || !restarted {
		t.Fatal(err)
	}
	if want := []string{root + "/app/data:/x -hR 64321:64322 /x"}; !slices.Equal(made, want) {
		t.Fatalf("%q", made)
	}
}
