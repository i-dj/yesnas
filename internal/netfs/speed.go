package netfs

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"yesnas/internal/httpx"
	"yesnas/internal/steady"
)

// Speed is the result of one speed test: bytes per second, 0 if it could not be measured; Ping is how long listing a directory once takes (milliseconds).
type Speed struct {
	Write float64 `json:"write"`
	Read  float64 `json:"read"`
	Ping  float64 `json:"ping"`
	// Note says why an item is missing, such as cloud drive writes going to the local cache first
	Note string `json:"note,omitempty"`
	// At is the time of the test, in milliseconds
	At int64 `json:"at"`
}

const speedKey = "net.speed"

var speedMu sync.Mutex

// lastSpeeds is the latest speed test result for each mount point, stored in settings, so it remains after changing device or refreshing
func (sv *Service) lastSpeeds(ctx context.Context) map[string]Speed {
	m := map[string]Speed{}
	if sv.prefs != nil {
		_ = sv.prefs.Load(ctx, speedKey, &m)
	}
	return m
}

func (sv *Service) keepSpeed(ctx context.Context, dir string, s Speed) {
	if sv.prefs == nil {
		return
	}
	speedMu.Lock()
	defer speedMu.Unlock()
	m := sv.lastSpeeds(ctx)
	m[dir] = s
	_ = sv.prefs.Save(ctx, speedKey, m)
}

var netTypes = []string{"cifs", "smb3", "nfs", "nfs4", "fuse.rclone", "fuse.sshfs", "davfs", "fuse.davfs2", "fuse.s3fs"}

// mountType finds whether dir is the mount point of a network storage, and if so gives the file system type.
func mountType(dir string) string {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	kind := ""
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		if len(p) > 2 && unescape(p[1]) == dir {
			kind = p[2] // when mounted several times in the same place, the last one wins
		}
	}
	if slices.Contains(netTypes, kind) {
		return kind
	}
	return ""
}

// spaces and the like in /proc/mounts are written as \040
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// running is the location being tested and which step it is at (ping / write / read); the same location is tested only once at a time
var running sync.Map

const (
	chunk   = 1 << 20
	maxTime = 8 * time.Second
)

func (sv *Service) measure(ctx context.Context, dir string) (Speed, error) {
	kind := mountType(dir)
	if kind == "" {
		return Speed{}, errors.New("This isn't network storage")
	}
	step := new(atomic.Value)
	step.Store("ping")
	if _, busy := running.LoadOrStore(dir, step); busy {
		return Speed{}, errors.New("A speed test is running. Please wait.")
	}
	defer running.Delete(dir)
	var s Speed
	s.Ping = ping(dir)
	if kind == "fuse.rclone" {
		// writes to a mounted cloud drive land in the local cache first, so the result is inaccurate; instead upload a temporary file directly with rclone and download it back
		up, down, err := sv.cloudSpeed(ctx, dir, step)
		if err != nil {
			return s, err
		}
		s.Write, s.Read = up, down
		return s, nil
	}
	name := filepath.Join(dir, ".yesnas-speed-"+token())
	defer os.Remove(name)
	var err error
	step.Store("write")
	if s.Write, err = writeSome(ctx, name, 256<<20); err != nil {
		return s, errors.New("Couldn't write: " + err.Error())
	}
	step.Store("read")
	s.Read = readSome(ctx, name, 256<<20)
	return s, nil
}

// cloudSpeed uploads a 16 MB temporary file, downloads it back and deletes it, timing each
func (sv *Service) cloudSpeed(ctx context.Context, dir string, step *atomic.Value) (up, down float64, err error) {
	id := ""
	for _, m := range all(ctx) {
		if m.Mount == dir {
			id = m.ID
		}
	}
	if id == "" {
		return 0, 0, errors.New("Cloud drive not found")
	}
	tmp, err := os.MkdirTemp(os.Getenv("XDG_RUNTIME_DIR"), "yesnas-speed-")
	if err != nil {
		return 0, 0, err
	}
	defer os.RemoveAll(tmp)
	conf, root, err := sv.Configure(ctx, id, tmp)
	if err != nil {
		return 0, 0, err
	}
	defer sv.Renew(id, tmp) // rclone rewrites conf when it renews the login
	if !strings.HasSuffix(root, ":") {
		root = strings.TrimSuffix(root, "/") + "/"
	}
	const size = 16 << 20
	local := filepath.Join(tmp, "data")
	buf := make([]byte, size)
	_, _ = rand.Read(buf)
	if err = os.WriteFile(local, buf, 0o600); err != nil {
		return 0, 0, err
	}
	remote := root + ".yesnas-speed-" + token()
	rc := func(args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "rclone", append(args, "--config", conf, "--retries", "1", "--low-level-retries", "2", "--contimeout", "10s", "--timeout", "30s")...)
	}
	start := time.Now()
	step.Store("write")
	if out, err := rc("copyto", local, remote).CombinedOutput(); err != nil {
		return 0, 0, errors.New("Upload failed: " + lastLine(out))
	}
	up = size / time.Since(start).Seconds()
	defer exec.Command("rclone", "deletefile", remote, "--config", conf, "--retries", "2").Run()
	step.Store("read")
	cmd := rc("cat", remote)
	var n countWriter
	cmd.Stdout = &n
	start = time.Now()
	if err := cmd.Run(); err == nil && n >= size/2 {
		down = float64(n) / time.Since(start).Seconds()
	}
	return up, down, nil
}

type countWriter int64

func (c *countWriter) Write(p []byte) (int, error) {
	*c += countWriter(len(p))
	return len(p), nil
}

func lastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	l := lines[len(lines)-1]
	if len(l) > 120 {
		l = l[:120]
	}
	return l
}

func token() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ping takes the fastest of three directory listings
func ping(dir string) float64 {
	best := time.Duration(0)
	for range 3 {
		t := time.Now()
		f, err := os.Open(dir)
		if err != nil {
			return 0
		}
		_, _ = f.Readdirnames(1)
		f.Close()
		if d := time.Since(t); best == 0 || d < best {
			best = d
		}
	}
	return float64(best.Microseconds()) / 1000
}

// writeSome writes at most limit bytes or maxTime; it counts only when written to disk
func writeSome(ctx context.Context, name string, limit int64) (float64, error) {
	f, err := steady.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	buf := make([]byte, chunk)
	_, _ = rand.Read(buf) // random data, so it cannot be compressed
	start := time.Now()
	var n int64
	for n < limit && time.Since(start) < maxTime && ctx.Err() == nil {
		w, err := f.Write(buf)
		n += int64(w)
		if err != nil {
			return 0, err
		}
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	return float64(n) / time.Since(start).Seconds(), f.Close()
}

// readSome first makes the system drop this file's cache, then reads at most limit bytes or maxTime
func readSome(ctx context.Context, name string, limit int64) float64 {
	if name == "" {
		return 0
	}
	f, err := steady.Open(name)
	if err != nil {
		return 0
	}
	defer f.Close()
	_, _ = steady.Run(name, func() (any, error) {
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return nil, unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
	})
	buf := make([]byte, chunk)
	start := time.Now()
	var n int64
	for n < limit && time.Since(start) < maxTime && ctx.Err() == nil {
		r, err := f.Read(buf)
		n += int64(r)
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0
		}
	}
	if n < 4<<20 {
		return 0 // too little to measure accurately
	}
	return float64(n) / time.Since(start).Seconds()
}

func (sv *Service) speedRoute(mux *http.ServeMux) {
	// which step is being tested; empty when not testing
	mux.HandleFunc("GET /api/v1/mounts/speed/step", func(w http.ResponseWriter, r *http.Request) {
		now := ""
		if v, ok := running.Load(filepath.Clean(r.URL.Query().Get("path"))); ok {
			now, _ = v.(*atomic.Value).Load().(string)
		}
		httpx.JSON(w, map[string]string{"step": now})
	})
	mux.HandleFunc("GET /api/v1/mounts/speed", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, sv.lastSpeeds(r.Context()))
	})
	mux.HandleFunc("POST /api/v1/mounts/speed", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Path string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&q) != nil || !filepath.IsAbs(q.Path) {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		s, err := sv.measure(ctx, filepath.Clean(q.Path))
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		s.At = time.Now().UnixMilli()
		sv.keepSpeed(context.WithoutCancel(r.Context()), filepath.Clean(q.Path), s)
		httpx.JSON(w, s)
	})
}
