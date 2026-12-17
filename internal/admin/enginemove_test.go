package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// bench is a Docker of its own next to the system's: other folders, sockets and no network. It needs root, so it runs only when asked:
//
//	go test -c -o /tmp/admin.test ./internal/admin
//	sudo YESNAS_ENGINE_TEST=<folder> YESNAS_ENGINE_OTHER=<folder on another file system> YESNAS_ENGINE_IMAGE=<docker save file> /tmp/admin.test -test.run EngineMove -test.v
type bench struct {
	*EngineMover
	t     *testing.T
	dir   string
	procs []*exec.Cmd
	fail  bool // starting in the new folder fails
}

func newBench(t *testing.T) *bench {
	dir := os.Getenv("YESNAS_ENGINE_TEST")
	if dir == "" {
		t.Skip("needs root and Docker")
	}
	dir, err := os.MkdirTemp(dir, "bench-")
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, dir: dir}
	p := func(s string) string { return filepath.Join(dir, s) }
	conf := fmt.Sprintf(`{"hosts":["unix://%s"],"exec-root":%q,"pidfile":%q,"bridge":"none","iptables":false,"ip6tables":false,"containerd":%q,"live-restore":true}`,
		p("d.sock"), p("run-docker"), p("docker.pid"), p("run-containerd/c.sock"))
	if err := errors.Join(os.WriteFile(p("daemon.json"), []byte(conf), 0o644), os.MkdirAll(p("old/docker"), 0o710), os.MkdirAll(p("old/containerd"), 0o710)); err != nil {
		t.Fatal(err)
	}
	b.EngineMover = &EngineMover{
		files: engineFiles{p("daemon.json"), p("containerd.toml"), map[string]string{"docker": p("docker.conf")}},
		def:   [2]string{p("old/docker"), p("old/containerd")}, state: p("state.json"), stop: b.halt, start: b.launch,
		docker: func(ctx context.Context, args ...string) (string, error) {
			return dockerCLI(exec.CommandContext(ctx, "docker", append([]string{"-H", "unix://" + p("d.sock")}, args...)...))
		},
	}
	// the defaults of this engine have to be written down, as the programs' own defaults are the system's folders
	b.write(b.def)
	t.Cleanup(func() {
		if out, err := b.docker(context.Background(), "ps", "-aq"); err == nil {
			for _, id := range strings.Fields(out) {
				_, _ = b.docker(context.Background(), "rm", "-f", id)
			}
		}
		_ = b.halt(context.Background())
		_ = exec.Command("sh", "-c", `grep -F "$0" /proc/self/mountinfo | cut -d" " -f5 | tac | xargs -r umount`, dir).Run()
		if !t.Failed() {
			_ = os.RemoveAll(dir)
		}
	})
	if err := b.launch(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.run0("load", "-i", os.Getenv("YESNAS_ENGINE_IMAGE"))
	return b
}

func (b *bench) write(roots [2]string) {
	old, _ := os.ReadFile(b.files.daemon)
	d, err := withDataRoot(old, roots[0])
	if err := errors.Join(err, os.WriteFile(b.files.daemon, d, 0o644), os.WriteFile(b.files.containerd, withContainerdRoot([]byte("version = 2\n"), roots[1]), 0o644)); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) halt(context.Context) error {
	for i := range b.procs {
		c := b.procs[len(b.procs)-1-i]
		_ = c.Process.Signal(os.Interrupt)
		_ = c.Wait()
	}
	b.procs = nil
	return nil
}

func (b *bench) launch(ctx context.Context) error {
	now, _ := b.current()
	if b.fail && now != b.def {
		return errors.New("told to fail")
	}
	// what happens on the system when the folder is reset to the default: the settings are gone and the programs use their own
	if f, _ := os.ReadFile(b.files.daemon); !strings.Contains(string(f), "data-root") {
		b.write(b.def)
	}
	log, err := os.OpenFile(filepath.Join(b.dir, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	for _, args := range [][]string{
		{"containerd", "-c", b.files.containerd, "-a", filepath.Join(b.dir, "run-containerd/c.sock"), "--state", filepath.Join(b.dir, "run-containerd")},
		{"dockerd", "--config-file", b.files.daemon},
	} {
		c := exec.Command(args[0], args[1:]...)
		c.Stdout, c.Stderr = log, log
		if err := c.Start(); err != nil {
			return err
		}
		b.procs = append(b.procs, c)
		time.Sleep(time.Second)
	}
	for range 60 {
		if _, err = b.docker(ctx, "info"); err == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return err
}

func (b *bench) run0(args ...string) string {
	b.t.Helper()
	out, err := b.docker(context.Background(), args...)
	if err != nil {
		b.t.Fatalf("docker %v: %v", args, err)
	}
	return out
}

// fill starts one container that always writes, one that is stopped, and puts a file with odd properties in a volume.
func (b *bench) fill() {
	img := strings.Fields(b.run0("images", "-q"))[0]
	base := []string{"run", "-d", "--network", "none", "--user", "0", "--entrypoint", "sh"}
	b.run0(append(base, "--name", "writer", "--restart", "always", "-v", "data:/v", img, "-c", `echo layer > /in-layer; trap "echo end >> /v/log; exit" TERM; while :; do echo $((n=n+1)) >> /v/log; sleep 0.05; done`)...)
	b.run0(append(base, "--name", "idle", "-v", "/anon", img, "-c", "echo x > /anon/f")...)
	b.run0("exec", "writer", "sh", "-c", "echo hard > /v/a; ln /v/a /v/b; ln -s a /v/c; chown 70:71 /v/a; chmod 640 /v/a")
	time.Sleep(time.Second)
}

func (b *bench) check(roots [2]string) {
	b.t.Helper()
	if got := b.run0("info", "-f", "{{.DockerRootDir}}"); got != roots[0] {
		b.t.Fatalf("docker runs in %s, want %s", got, roots[0])
	}
	if got := b.run0("exec", "writer", "sh", "-c", "cat /in-layer; cat /v/c; stat -c '%u %g %a %h' /v/b"); got != "layer\nhard\n70 71 640 2" {
		b.t.Fatalf("files changed: %q", got)
	}
	if got := b.run0("ps", "-a", "--format", "{{.Names}} {{.State}}"); !strings.Contains(got, "writer running") || !strings.Contains(got, "idle exited") {
		b.t.Fatal(got)
	}
	// every line is there once, in order: nothing written while copying is lost
	want := 1
	for _, l := range strings.Fields(b.run0("exec", "writer", "cat", "/v/log")) {
		if l == "end" {
			want = 1
			continue
		}
		if l != fmt.Sprint(want) && l != "1" {
			b.t.Fatalf("log has %s, want %d", l, want)
		}
		if l == "1" {
			want = 1
		}
		want++
	}
	b.run0("restart", "-t", "1", "writer")
	b.run0("run", "--rm", "--network", "none", "--entrypoint", "true", strings.Fields(b.run0("images", "-q"))[0])
	if exists(b.state) {
		b.t.Fatal("the state file is still there")
	}
}

func (b *bench) go0(root string) EngineProgress {
	b.t.Helper()
	if err := b.Start(context.Background(), root); err != nil {
		b.t.Fatal(err)
	}
	return b.wait()
}

func (b *bench) wait() EngineProgress {
	last := ""
	for b.Busy() {
		if p := b.Progress(); p.Step != last {
			last = p.Step
			b.t.Logf("%3.0f%% %s", p.Pct, p.Step)
		}
		time.Sleep(20 * time.Millisecond)
	}
	p := b.Progress()
	b.t.Logf("%+v", p)
	return p
}

func (b *bench) target(other bool) string {
	at := b.dir
	if other {
		var err error
		if at, err = os.MkdirTemp(os.Getenv("YESNAS_ENGINE_OTHER"), "to-"); err != nil {
			b.t.Fatal(err)
		}
		b.t.Cleanup(func() { _ = os.RemoveAll(at) })
	}
	root := filepath.Join(at, "docker/.engine")
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		b.t.Fatal(err)
	}
	return root
}

// There and back, on the same and on another file system.
func TestEngineMove(t *testing.T) {
	for _, other := range []bool{false, true} {
		t.Run(fmt.Sprint("other=", other), func(t *testing.T) {
			b := newBench(t)
			b.fill()
			root := b.target(other)
			if p := b.go0(root); p.Error != "" || len(p.Warn) > 0 {
				t.Fatal(p)
			}
			b.check(b.roots(root))
			if exists(b.def[0]) || exists(b.def[1]) {
				t.Fatal("the old data is still there")
			}
			// something is in the old place again; it is put aside
			_ = os.MkdirAll(b.def[0]+"/x", 0o755)
			if p := b.go0(""); p.Error != "" || len(p.Warn) != 1 || !strings.Contains(p.Warn[0], ".old-") {
				t.Fatal(p)
			}
			b.check(b.def)
			if exists(root) {
				t.Fatal("the new folder is still there")
			}
		})
	}
}

// Docker doesn't start in the new folder: everything goes back.
func TestEngineMoveUndo(t *testing.T) {
	for _, other := range []bool{false, true} {
		t.Run(fmt.Sprint("other=", other), func(t *testing.T) {
			b := newBench(t)
			b.fill()
			root := b.target(other)
			b.fail = true
			if p := b.go0(root); !strings.Contains(p.Error, "told to fail") || strings.Contains(p.Error, "also failed") {
				t.Fatal(p)
			}
			b.check(b.def)
			if exists(root) {
				t.Fatal("the new folder is still there")
			}
		})
	}
}

// The power goes out: the job is read from the file again. Every state a move can be left in is tried.
func TestEngineMoveResume(t *testing.T) {
	for _, other := range []bool{false, true} {
		for _, at := range []string{"copied", "half", "all", "set", "started", "done"} {
			if at == "half" && other {
				continue
			}
			t.Run(fmt.Sprint("other=", other, " at=", at), func(t *testing.T) {
				b := newBench(t)
				b.fill()
				ctx, root := t.Context(), b.target(other)
				job, err := b.plan(ctx, root)
				if err != nil {
					t.Fatal(err)
				}
				if err := markEngine(root); err != nil {
					t.Fatal(err)
				}
				upTo := slices.Index([]string{"copied", "half", "all", "set", "started", "done"}, at)
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				if other {
					must(b.copy(ctx, job, func(float64) {}))
				}
				if upTo > 0 {
					job.Up, _ = b.list(ctx, "ps", "-q", "--no-trunc")
					job.Stopped = true
					b.run0("stop", "writer")
					must(b.stop(ctx))
					must(unmountIn(job.From[0]))
					for i := range job.From {
						if other {
							must(mirror(ctx, job.From[i], job.To[i], func(float64) {}))
						} else if upTo > 1 || i == 0 {
							must(os.Rename(job.From[i], job.To[i]))
						}
					}
				}
				if upTo > 2 {
					must(b.files.set(ctx, root))
				}
				if upTo > 3 {
					must(b.start(ctx))
				}
				job.Done = upTo > 4
				must(b.save(job))

				c, _ := json.Marshal(job)
				t.Logf("%s", c[:80])
				b.Recover(ctx)
				p := b.wait()
				if job.Done {
					if p.Error != "" {
						t.Fatal(p)
					}
					b.check(b.roots(root))
				} else {
					if !strings.HasPrefix(p.Error, "The move was interrupted, so") {
						t.Fatal(p)
					}
					b.check(b.def)
				}
			})
		}
	}
}
