// Package procinfo lists processes and judges risk: normal, to be confirmed, suspicious, dangerous.
// Reading each process's program file must run in the root component; the web side then adjusts by the user's "trust" and "isolate".
package procinfo

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	Normal  = "normal"  // the origin can be verified and the behavior fits the service's purpose
	Unknown = "unknown" // the origin or purpose cannot be confirmed for now
	Suspect = "suspect" // has a specific anomaly
	Danger  = "danger"  // matches a high-confidence malicious signature
)

type Proc struct {
	PID   int    `json:"pid"`
	Name  string `json:"name"`
	Cmd   string `json:"cmd"` // full command line, at most 300 characters
	User  string `json:"user"`
	UID   uint32 `json:"-"`
	Exe   string `json:"exe,omitempty"` // program file
	Hash  string `json:"hash,omitempty"`
	Ticks uint64 `json:"ticks"` // CPU time used
	Mem   uint64 `json:"mem"`
	Stop  bool   `json:"stop,omitempty"` // paused (isolated)
	Class string `json:"class,omitempty"`
	Why   string `json:"why,omitempty"` // basis for the judgment
}

// Common mining programs
var miners = []string{"xmrig", "xmr-stak", "kdevtmpfsi", "kinsing", "minerd", "cpuminer", "cgminer", "bfgminer", "nbminer", "lolminer", "phoenixminer", "ethminer", "srbminer", "t-rex", "nanominer", "teamredminer"}

var dockerID = regexp.MustCompile(`docker[-/]([0-9a-f]{12})`)

// List reads all processes (except kernel threads); when judge is true it judges risk, and only root can read the program files.
func List(ctx context.Context, judge bool) []Proc {
	users := passwd()
	page := uint64(os.Getpagesize())
	es, _ := os.ReadDir("/proc")
	var boxes map[string]string
	out := make([]Proc, 0, len(es))
	for _, e := range es {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}
		dir := "/proc/" + e.Name()
		raw, err := os.ReadFile(dir + "/cmdline")
		if err != nil || len(raw) == 0 {
			continue // kernel threads have no command line and use no memory
		}
		stat, err := os.ReadFile(dir + "/stat")
		if err != nil {
			continue
		}
		s := string(stat)
		end := strings.LastIndexByte(s, ')')
		if end < 0 {
			continue
		}
		f := strings.Fields(s[end+1:])
		if len(f) < 22 {
			continue
		}
		ut, _ := strconv.ParseUint(f[11], 10, 64)
		st, _ := strconv.ParseUint(f[12], 10, 64)
		rss, _ := strconv.ParseUint(f[21], 10, 64)
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		comm, _ := os.ReadFile(dir + "/comm")
		name := strings.TrimSpace(string(comm)) // the name the kernel records is at most 15 characters, and the one in the command line is fuller
		if b := filepath.Base(args[0]); b != "" && b != "." && !strings.ContainsAny(b, " :") {
			name = b
		}
		cmd := strings.Join(args, " ")
		if r := []rune(cmd); len(r) > 300 {
			cmd = string(r[:300]) + "…"
		}
		p := Proc{PID: pid, Name: name, Cmd: cmd, Ticks: ut + st, Mem: rss * page, Stop: f[0] == "T"}
		if info, err := os.Stat(dir); err == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				p.UID = st.Uid
				p.User = users[st.Uid]
				if p.User == "" {
					p.User = strconv.Itoa(int(st.Uid))
				}
			}
		}
		if judge {
			if boxes == nil {
				boxes = containers(ctx)
			}
			judgeProc(&p, dir, boxes)
		}
		out = append(out, p)
	}
	return out
}

func passwd() map[uint32]string {
	users := map[uint32]string{}
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return users
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Split(sc.Text(), ":")
		if len(p) > 2 {
			if id, err := strconv.ParseUint(p[2], 10, 32); err == nil {
				users[uint32(id)] = p[0]
			}
		}
	}
	return users
}

// containers is the running containers: the first 12 characters of the ID to "name (image)"
func containers(ctx context.Context) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "docker", "ps", "--no-trunc", "--format", "{{.ID}}\t{{.Names}}\t{{.Image}}").Output()
	m := map[string]string{}
	for l := range strings.Lines(string(out)) {
		if f := strings.Split(strings.TrimSpace(l), "\t"); len(f) == 3 && len(f[0]) >= 12 {
			m[f[0][:12]] = f[1] + " (" + f[2] + ")"
		}
	}
	return m
}

func judgeProc(p *Proc, dir string, boxes map[string]string) {
	exe, err := os.Readlink(dir + "/exe")
	if err != nil {
		p.Class, p.Why = Unknown, "Couldn't read the program file"
		return
	}
	deleted := strings.HasSuffix(exe, " (deleted)")
	exe = strings.TrimSuffix(exe, " (deleted)")
	p.Exe = exe
	box, cgroup := "", ""
	if cg, err := os.ReadFile(dir + "/cgroup"); err == nil {
		cgroup = string(cg)
		if m := dockerID.FindStringSubmatch(cgroup); m != nil {
			box = m[1]
		}
	}
	low := strings.ToLower(p.Name)
	base := strings.ToLower(filepath.Base(exe))
	tmp := strings.HasPrefix(exe, "/tmp/") || strings.HasPrefix(exe, "/var/tmp/") || strings.HasPrefix(exe, "/dev/shm/")
	switch {
	case slices.ContainsFunc(miners, func(m string) bool { return strings.HasPrefix(low, m) || strings.HasPrefix(base, m) }):
		p.Class, p.Why = Danger, "Same name as a common crypto miner"
	case tmp && box == "" && p.UID == 0:
		p.Class, p.Why = Danger, "Runs from a temporary folder with admin privileges, which is typical of malware"
	case tmp && box == "":
		p.Class, p.Why = Suspect, "Runs from a temporary folder, which normal programs rarely do"
	case box != "":
		if name := boxes[box]; name != "" {
			p.Class, p.Why = Normal, "Container "+name
		} else {
			p.Class, p.Why = Unknown, "Runs in a container, but the container couldn't be found"
		}
	case ours(exe, cgroup):
		p.Class, p.Why = Normal, "YesNAS"
	case strings.HasPrefix(exe, "/snap/"):
		p.Class, p.Why = Normal, "Snap package"
	default:
		pkg, sum := owner(exe)
		switch {
		case pkg != "" && deleted:
			p.Class, p.Why = Normal, fmt.Sprintf("From package %s. Updated; the new version is used after a restart.", pkg)
		case pkg != "" && sum != "" && !sameMD5(exe, sum):
			p.Class, p.Why = Suspect, "The program file differs from the one in package "+pkg+" and may have been replaced"
		case pkg != "":
			p.Class, p.Why = Normal, "From package "+pkg
		case deleted:
			p.Class, p.Why = Suspect, "The program file was deleted but it's still running, a common way for malware to hide"
		case p.UID == 0:
			p.Class, p.Why = Suspect, "Runs with admin privileges but doesn't belong to any package"
		default:
			p.Class, p.Why = Unknown, "Doesn't belong to any package; its origin can't be confirmed yet"
		}
	}
	if !deleted {
		p.Hash = fileHash(exe)
	}
}

/* —— packages: which package installed this file, and its MD5 —— */

var pkgs struct {
	sync.Mutex
	at    time.Time
	owner map[string]string // file → package
	sums  map[string]string // file → md5
}

func owner(path string) (pkg, sum string) {
	pkgs.Lock()
	defer pkgs.Unlock()
	info, _ := os.Stat("/var/lib/dpkg/info")
	if pkgs.owner == nil || info != nil && info.ModTime().After(pkgs.at) {
		pkgs.owner, pkgs.sums = map[string]string{}, map[string]string{}
		pkgs.at = time.Now()
		lists, _ := filepath.Glob("/var/lib/dpkg/info/*.list")
		for _, l := range lists {
			name := strings.TrimSuffix(filepath.Base(l), ".list")
			name, _, _ = strings.Cut(name, ":")
			b, _ := os.ReadFile(l)
			for f := range strings.Lines(string(b)) {
				if f = strings.TrimSpace(f); strings.Contains(f, "bin/") || strings.Contains(f, "/lib") {
					pkgs.owner[f] = name
				}
			}
		}
		sums, _ := filepath.Glob("/var/lib/dpkg/info/*.md5sums")
		for _, l := range sums {
			b, _ := os.ReadFile(l)
			for f := range strings.Lines(string(b)) {
				if s, file, ok := strings.Cut(strings.TrimSpace(f), "  "); ok {
					pkgs.sums["/"+file] = s
				}
			}
		}
	}
	// /bin and /sbin are now links to /usr, and the package may record either
	for _, p := range []string{path, strings.TrimPrefix(path, "/usr")} {
		if n := pkgs.owner[p]; n != "" {
			return n, cmpOr(pkgs.sums[p], pkgs.sums[path])
		}
	}
	return "", ""
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Computed files are remembered by size and modification time, so they need not be recomputed every time
type fileKey struct {
	path string
	size int64
	mod  time.Time
}

var sumCache = struct {
	sync.Mutex
	md5, sha map[fileKey]string
}{md5: map[fileKey]string{}, sha: map[fileKey]string{}}

func digest(path string, sha bool) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	k := fileKey{path, info.Size(), info.ModTime()}
	sumCache.Lock()
	m := sumCache.md5
	if sha {
		m = sumCache.sha
	}
	if v, ok := m[k]; ok {
		sumCache.Unlock()
		return v
	}
	sumCache.Unlock()
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var v string
	if sha {
		h := sha256.New()
		_, _ = io.Copy(h, f)
		v = hex.EncodeToString(h.Sum(nil))
	} else {
		h := md5.New()
		_, _ = io.Copy(h, f)
		v = hex.EncodeToString(h.Sum(nil))
	}
	sumCache.Lock()
	m[k] = v
	sumCache.Unlock()
	return v
}

func sameMD5(path, want string) bool { return digest(path, false) == want }
func fileHash(path string) string    { return digest(path, true) }

// Pause isolates: it pauses the process, which no longer runs but still exists and can be resumed at any time. If exe does not match, the process has been replaced.
func Pause(pid int, exe string, on bool) error {
	sig := syscall.SIGCONT
	if on {
		sig = syscall.SIGSTOP
	}
	return signal(pid, exe, sig)
}

// End ends a process immediately.
func End(pid int, exe string) error { return signal(pid, exe, syscall.SIGKILL) }

func signal(pid int, exe string, sig syscall.Signal) error {
	if pid <= 1 || pid == os.Getpid() || pid == os.Getppid() {
		return errProtected
	}
	got, _ := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	got = strings.TrimSuffix(got, " (deleted)")
	if got == "" || got != exe {
		return errGone
	}
	cg, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if ours(got, string(cg)) {
		return errProtected
	}
	return syscall.Kill(pid, sig)
}

// ours is YesNAS's own process: installed in a fixed place, or started by a YesNAS systemd service
func ours(exe, cgroup string) bool {
	return strings.HasPrefix(exe, "/opt/yesnas/") || strings.HasPrefix(exe, "/usr/local/lib/yesnas/") || strings.HasSuffix(exe, "/yesnas-helper") ||
		strings.Contains(cgroup, "/yesnas-web.service") || strings.Contains(cgroup, "/yesnas.service") || strings.Contains(cgroup, "/yesnas-helper.service") || strings.Contains(cgroup, "/yesnas-ai.service")
}

type procErr string

func (e procErr) Error() string { return string(e) }

const (
	errProtected = procErr("This process can't be isolated")
	errGone      = procErr("The process has already ended")
)
