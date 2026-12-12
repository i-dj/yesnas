// Package steady reads and writes network storage that may hang, so it cannot drag down the whole program.
//
// When network storage stops responding, even closing its files can hang. When another program is started (fork), the child must first close the files inherited from this program;
// if that step hangs, Go's scheduler stalls with it and the whole web page stops loading. So files on network storage are opened only in a dedicated thread,
// which has its own file table that child processes cannot see; if there is no response for too long it gives up and the thread waits on its own.
package steady

import (
	"bytes"
	"errors"
	"io"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// ErrStuck means the network storage has not responded for too long.
var ErrStuck = errors.New("The storage isn't responding. Try again later.")

// Patience is the longest a single read or write waits.
var Patience = 90 * time.Second

// Stuck is called on giving up, with the mount point that hung.
var Stuck func(mount string)

// File is an open file; for local files it is *os.File.
type File interface {
	io.ReadWriteSeeker
	io.ReaderAt
	io.WriterAt
	io.Closer
	Name() string
	Stat() (os.FileInfo, error)
	Readdir(n int) ([]os.FileInfo, error)
	Truncate(size int64) error
	Sync() error
	Chmod(mode os.FileMode) error
}

var escaped = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

// remote gives the mount point when path is on network storage.
func remote(path string) string {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return ""
	}
	if p, err := filepath.Abs(path); err == nil {
		path = p
	}
	// if the mount point's own path is enough, do not touch the storage; a local path may contain a link to network storage
	if m := under(string(b), path); m != "" {
		return m
	}
	for p, rest := path, ""; ; {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return under(string(b), filepath.Join(real, rest))
		}
		up := filepath.Dir(p)
		if up == p {
			return ""
		}
		p, rest = up, filepath.Join(filepath.Base(p), rest)
	}
}

// mounts yields each mount point and whether it is network storage.
func mounts(info string) iter.Seq2[string, bool] {
	return func(yield func(string, bool) bool) {
		for l := range strings.Lines(info) {
			left, right, ok := strings.Cut(l, " - ")
			f, r := strings.Fields(left), strings.Fields(right)
			if !ok || len(f) < 5 || len(r) < 1 {
				continue
			}
			net := r[0] == "fuse" || strings.HasPrefix(r[0], "fuse.") || slices.Contains([]string{"cifs", "smb3", "nfs", "nfs4", "davfs"}, r[0])
			if !yield(escaped.Replace(f[4]), net) {
				return
			}
		}
	}
}

// Holds reports that dir contains a network storage mount point at this level.
func Holds(dir string) bool {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	for at, net := range mounts(string(b)) {
		if net && filepath.Dir(at) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

func under(info, path string) string {
	best, net := "", false
	for at, is := range mounts(info) {
		// when the same place is mounted several times, later ones cover earlier ones
		if len(at) >= len(best) && (path == at || strings.HasPrefix(path, strings.TrimSuffix(at, "/")+"/")) {
			best, net = at, is
		}
	}
	if !net {
		return ""
	}
	return best
}

// alone runs jobs one by one in a thread with its own file table until it is closed.
func alone(jobs <-chan func()) {
	ready := make(chan bool)
	var start func()
	start = func() {
		runtime.LockOSThread() // never unlock: the thread exits with it, so the file table is never used by other code
		if unix.Gettid() == unix.Getpid() {
			// the main thread cannot be changed, /proc/self refers to it; hold it and switch to another thread
			go start()
			<-ready
			runtime.UnlockOSThread()
			return
		}
		apart()
		close(ready)
		for f := range jobs {
			f()
		}
	}
	go start()
}

var keep = []string{"anon_inode:[eventpoll]", "anon_inode:[eventfd]"}

// apart gives the current thread its own file table and closes the copied files in it: network connections are kept, so the peer thinks they are still up.
// Go's own epoll and eventfd must stay: garbage collection may use them in this thread, and without them the whole program exits.
func apart() {
	if unix.Unshare(unix.CLONE_FILES) != nil {
		return
	}
	const dir = "/proc/thread-self/fd"
	list, _ := os.ReadDir(dir)
	for _, x := range list {
		n, err := strconv.Atoi(x.Name())
		to, e := os.Readlink(dir + "/" + x.Name())
		if err != nil || e != nil || n < 3 || slices.Contains(keep, filepath.Base(to)) {
			continue
		}
		_ = unix.Close(n)
	}
}

func gone(mount string) error {
	if Stuck != nil {
		go Stuck(mount)
	}
	return ErrStuck
}

// Run does f in a dedicated thread when path is on network storage. Files f opens must be closed by f itself, and it must not start programs.
func Run[T any](path string, f func() (T, error)) (T, error) {
	mount := remote(path)
	if mount == "" {
		return f()
	}
	type result struct {
		v   T
		err error
	}
	out, jobs := make(chan result, 1), make(chan func(), 1)
	jobs <- func() {
		v, err := f()
		out <- result{v, err}
	}
	close(jobs)
	alone(jobs)
	t := time.NewTimer(Patience)
	defer t.Stop()
	select {
	case r := <-out:
		return r.v, r.err
	case <-t.C:
		var none T
		return none, gone(mount)
	}
}

func ReadFile(path string) ([]byte, error) {
	return Run(path, func() ([]byte, error) { return os.ReadFile(path) })
}

func WriteFile(path string, b []byte, mode os.FileMode) error {
	b = bytes.Clone(b)
	_, err := Run(path, func() (any, error) { return nil, os.WriteFile(path, b, mode) })
	return err
}

func Open(path string) (File, error) { return OpenFile(path, os.O_RDONLY, 0) }

func OpenFile(path string, flag int, mode os.FileMode) (File, error) {
	return With(path, func() (*os.File, error) { return os.OpenFile(path, flag, mode) })
}

// Answers checks whether the network storage at path is responding now.
func Answers(path string) error {
	mount := remote(path)
	if mount == "" {
		return nil
	}
	done := make(chan struct{})
	go func() {
		var st unix.Statfs_t
		_ = unix.Statfs(mount, &st)
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(10 * time.Second):
		return ErrStuck
	}
}

// With opens a file under path using open.
func With(path string, open func() (*os.File, error)) (File, error) {
	mount := remote(path)
	if mount == "" {
		f, err := open()
		if err != nil {
			return nil, err // do not treat a nil *os.File as a File
		}
		return f, nil
	}
	x := &file{mount: mount, jobs: make(chan func(), 1)}
	alone(x.jobs)
	var f *os.File
	var name string
	err := do(x, func() error {
		g, err := open()
		if err != nil {
			return err
		}
		f, name = g, g.Name()
		return nil
	})
	if err != nil {
		// if it opened after waiting too long, the thread closes it when it finishes
		x.drop(func() {
			if f != nil {
				_ = f.Close()
			}
		})
		return nil, err
	}
	x.f, x.name = f, name
	return x, nil
}

// all operations on file are queued to its own thread.
type file struct {
	mount, name string
	f           *os.File // only its thread may use it
	mu          sync.Mutex
	jobs        chan func()
	err         error // after hanging or closing
}

// do hands work to the thread and waits for it. If it did not finish in time f may still be running, so f must not touch the caller's memory.
func do(x *file, f func() error) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.err != nil {
		return x.err
	}
	done := make(chan error, 1)
	x.jobs <- func() { done <- f() }
	t := time.NewTimer(Patience)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
		x.err = gone(x.mount)
		return x.err
	}
}

// drop lets the thread finish its last job and end.
func (x *file) drop(last func()) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.err == nil || x.err == ErrStuck {
		x.err = os.ErrClosed
		x.jobs <- last
		close(x.jobs)
	}
}

func (x *file) Close() error {
	err := do(x, func() error { return x.f.Close() })
	switch err {
	case os.ErrClosed:
		return err
	case ErrStuck: // the thread has not returned; close after it does; closing an already closed one is harmless
	}
	x.drop(func() { _ = x.f.Close() })
	return err
}

const most = 1 << 20

type moved struct {
	n   int
	err error
}

// in reads using its own memory, then copies to p; out is the reverse.
func (x *file) in(p []byte, read func([]byte) (int, error)) (int, error) {
	b, r := make([]byte, min(len(p), most)), new(moved)
	if err := do(x, func() error { r.n, r.err = read(b); return nil }); err != nil {
		return 0, err
	}
	return copy(p, b[:r.n]), r.err
}

func (x *file) out(p []byte, write func([]byte) (int, error)) (n int, err error) {
	for first := true; first || len(p) > 0 && err == nil; first = false {
		b, r := bytes.Clone(p[:min(len(p), most)]), new(moved)
		if err := do(x, func() error { r.n, r.err = write(b); return nil }); err != nil {
			return n, err
		}
		n, p, err = n+r.n, p[r.n:], r.err
	}
	return n, err
}

func (x *file) Name() string                { return x.name }
func (x *file) Read(p []byte) (int, error)  { return x.in(p, x.f.Read) }
func (x *file) Write(p []byte) (int, error) { return x.out(p, x.f.Write) }
func (x *file) Truncate(n int64) error      { return do(x, func() error { return x.f.Truncate(n) }) }
func (x *file) Sync() error                 { return do(x, x.f.Sync) }
func (x *file) Chmod(m os.FileMode) error   { return do(x, func() error { return x.f.Chmod(m) }) }

// ReadAt succeeds only when the buffer is filled.
func (x *file) ReadAt(p []byte, at int64) (n int, err error) {
	for first := true; first || n < len(p) && err == nil; first = false {
		var k int
		k, err = x.in(p[n:], func(b []byte) (int, error) { return x.f.ReadAt(b, at+int64(n)) })
		n += k
	}
	if n == len(p) && err == io.EOF {
		err = nil
	}
	return n, err
}

func (x *file) WriteAt(p []byte, at int64) (int, error) {
	return x.out(p, func(b []byte) (int, error) {
		n, err := x.f.WriteAt(b, at)
		at += int64(n)
		return n, err
	})
}

func (x *file) Seek(at int64, from int) (int64, error) {
	var n int64
	r := &n
	if err := do(x, func() (err error) { *r, err = x.f.Seek(at, from); return err }); err != nil {
		return 0, err
	}
	return n, nil
}

func (x *file) Stat() (os.FileInfo, error) {
	r := new(os.FileInfo)
	if err := do(x, func() (err error) { *r, err = x.f.Stat(); return err }); err != nil {
		return nil, err
	}
	return *r, nil
}

func (x *file) Readdir(n int) ([]os.FileInfo, error) {
	r := new([]os.FileInfo)
	if err := do(x, func() (err error) { *r, err = x.f.Readdir(n); return err }); err != nil && err != io.EOF {
		return nil, err
	} else {
		return *r, err
	}
}
