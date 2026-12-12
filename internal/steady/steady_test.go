package steady

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// go test records files it has opened here
func init() { keep = append(keep, "testlog.txt") }

func TestUnder(t *testing.T) {
	info := `1 0 8:1 / / rw - ext4 /dev/sda1 rw
2 1 0:5 / /mnt/net1 rw - fuse.rclone r: rw
3 1 0:6 / /mnt/a\040b rw - cifs //x/y rw
4 1 0:7 / /mnt/ntfs rw - fuseblk /dev/sdb rw
5 2 8:1 / /mnt/net1/local rw - ext4 /dev/sdc rw
`
	for path, want := range map[string]string{"/home/x": "", "/mnt/net1": "/mnt/net1", "/mnt/net1/a/b": "/mnt/net1", "/mnt/net10/a": "", "/mnt/a b/c": "/mnt/a b", "/mnt/ntfs/a": "", "/mnt/net1/local/a": ""} {
		if got := under(info, path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

// private opens a local file but through a dedicated thread.
func private(t *testing.T, path string, flag int) *file {
	t.Helper()
	x := &file{mount: "/mnt/x", name: path, jobs: make(chan func(), 1)}
	alone(x.jobs)
	if err := do(x, func() (err error) { x.f, err = os.OpenFile(path, flag, 0o600); return err }); err != nil {
		t.Fatal(err)
	}
	return x
}

func TestFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a")
	want := make([]byte, 5<<20+123)
	_, _ = rand.Read(want)
	var wait sync.WaitGroup
	for i := range 40 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			p := p + string(rune('a'+i%26)) + string(rune('a'+i/26))
			x := private(t, p, os.O_CREATE|os.O_RDWR)
			if n, err := x.Write(want); n != len(want) || err != nil {
				t.Error(n, err)
			}
			if at, err := x.Seek(0, io.SeekStart); at != 0 || err != nil {
				t.Error(at, err)
			}
			got, err := io.ReadAll(x)
			if err != nil || !bytes.Equal(got, want) {
				t.Error("read", err)
			}
			b := make([]byte, 2<<20)
			if n, err := x.ReadAt(b, 1000); n != len(b) || err != nil || !bytes.Equal(b, want[1000:1000+len(b)]) {
				t.Error("read at", n, err)
			}
			if n, err := x.ReadAt(b, int64(len(want))-10); n != 10 || err != io.EOF {
				t.Error("read at end", n, err)
			}
			if err := exec.Command("true").Run(); err != nil {
				t.Error(err)
			}
			if err := x.Close(); err != nil {
				t.Error(err)
			}
			if _, err := x.Read(b); !errors.Is(err, os.ErrClosed) {
				t.Error("closed", err)
			}
			if err := x.Close(); !errors.Is(err, os.ErrClosed) {
				t.Error("close twice", err)
			}
		}()
	}
	wait.Wait()
}

// Opened files are not in this program's file table, and child processes cannot see them.
func TestHidden(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a")
	x := private(t, p, os.O_CREATE|os.O_RDWR)
	defer x.Close()
	list, _ := filepath.Glob("/proc/self/fd/*")
	if len(list) < 4 {
		t.Fatal("file table is empty", list)
	}
	for _, f := range list {
		if to, _ := os.Readlink(f); to == p {
			t.Error("visible", f)
		}
	}
}

func TestStuck(t *testing.T) {
	old := Patience
	Patience = 100 * time.Millisecond
	told := make(chan string, 9)
	Stuck = func(m string) { told <- m }
	defer func() { Patience, Stuck = old, nil }()
	p := filepath.Join(t.TempDir(), "pipe")
	if err := unix.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	x := private(t, p, os.O_RDWR) // nobody writes, so the read waits forever
	if _, err := x.Read(make([]byte, 10)); err != ErrStuck {
		t.Fatal(err)
	}
	if m := <-told; m != "/mnt/x" {
		t.Error(m)
	}
	if _, err := x.Read(make([]byte, 10)); err != ErrStuck {
		t.Error(err)
	}
	if err := x.Close(); err != ErrStuck {
		t.Error(err)
	}
	if err := exec.Command("true").Run(); err != nil {
		t.Error(err)
	}
	w, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString("x") // let it return
	w.Close()
}

func TestLocal(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a")
	if err := WriteFile(p, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := ReadFile(p); err != nil || string(b) != "hi" {
		t.Error(string(b), err)
	}
	f, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.(*os.File); !ok {
		t.Error("local files need no separate thread")
	}
	f.Close()
	if f, err := Open(p + "x"); err == nil || f != nil || !strings.Contains(err.Error(), "no such") {
		t.Error(f, err)
	}
}

// While constantly collecting memory, doing network I/O and starting programs, and reading and writing, Go itself must not fail.
func TestRuntime(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(5))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	dir, end := t.TempDir(), time.Now().Add(3*time.Second)
	var wait sync.WaitGroup
	for i := range 16 {
		wait.Go(func() {
			for n := 0; time.Now().Before(end); n++ {
				switch i % 4 {
				case 0:
					c, err := net.Dial("tcp", l.Addr().String())
					if err != nil {
						t.Error(err)
						return
					}
					_ = c.SetDeadline(time.Now().Add(5 * time.Second))
					b := make([]byte, 4)
					if _, err := c.Write([]byte("ping")); err != nil {
						t.Error(err)
					}
					if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
						t.Error(err)
					}
					c.Close()
				case 1:
					if out, err := exec.Command("echo", "hi").Output(); err != nil || string(out) != "hi\n" {
						t.Error(string(out), err)
					}
				default:
					x := private(t, filepath.Join(dir, strconv.Itoa(i)), os.O_CREATE|os.O_RDWR)
					for range 20 {
						if _, err := x.WriteAt(make([]byte, 100<<10), 0); err != nil {
							t.Error(err)
						}
						if _, err := x.ReadAt(make([]byte, 100<<10), 0); err != nil {
							t.Error(err)
						}
					}
					if err := x.Close(); err != nil {
						t.Error(err)
					}
				}
				if n%50 == 0 {
					runtime.GC()
				}
			}
		})
	}
	wait.Wait()
}
