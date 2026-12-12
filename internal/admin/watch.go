package admin

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"yesnas/internal/own"
)

// Watch is what intrusion monitoring looks at: key files, accounts that can log in, ports listening externally, and suspicious programs.
type Watch struct {
	Files    map[string]string `json:"files"` // path -> content digest
	Accounts []Account         `json:"accounts"`
	Ports    []Port            `json:"ports"`
	Procs    []Proc            `json:"procs"`
	Own      map[string]bool   `json:"own"` // files YesNAS changed itself that are still in that state
}

type Account struct {
	Name  string `json:"name"`
	UID   int    `json:"uid"`
	Home  string `json:"-"`
	Login bool   `json:"login"`          // has a usable login shell
	Ours  bool   `json:"ours,omitempty"` // an account YesNAS created for a user (the description field is yesnas-<id>)
	Admin bool   `json:"admin"`          // in the sudo, admin, wheel or root group
}

type Port struct {
	Proto string `json:"proto"`
	Addr  string `json:"addr"`
	Port  int    `json:"port"`
	Proc  string `json:"proc"`
	Ours  bool   `json:"ours,omitempty"` // opened by YesNAS itself or a service it manages
}

type Proc struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Exe  string `json:"exe"`
	Box  string `json:"box,omitempty"` // ID of the container it runs in
	Why  string `json:"why"`
}

func watch(ctx context.Context) (*Watch, error) {
	w := &Watch{Files: own.Files()}
	w.Own = own.Current(w.Files)
	keepFiles(ctx, w.Files)
	var err error
	if w.Accounts, err = accounts(); err != nil {
		return nil, err
	}
	w.Ports = listening(ctx)
	w.Procs = suspects()
	return w, nil
}

var noLogin = []string{"nologin", "false", "sync", "halt", "shutdown"}

func accounts() ([]Account, error) {
	admins := map[string]bool{}
	adminGID := map[string]bool{}
	if b, err := os.ReadFile("/etc/group"); err == nil {
		for l := range strings.Lines(string(b)) {
			f := strings.Split(strings.TrimSpace(l), ":")
			if len(f) < 4 || !slices.Contains([]string{"sudo", "admin", "wheel", "root"}, f[0]) {
				continue
			}
			adminGID[f[2]] = true
			for _, n := range strings.Split(f[3], ",") {
				if n != "" {
					admins[n] = true
				}
			}
		}
	}
	b, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return nil, err
	}
	var out []Account
	for l := range strings.Lines(string(b)) {
		f := strings.Split(strings.TrimSpace(l), ":")
		if len(f) < 7 {
			continue
		}
		uid, _ := strconv.Atoi(f[2])
		shell := filepath.Base(f[6])
		a := Account{Name: f[0], UID: uid, Home: f[5], Login: f[6] != "" && !slices.Contains(noLogin, shell), Admin: admins[f[0]] || adminGID[f[3]], Ours: strings.HasPrefix(f[4], "yesnas-") || f[2] == os.Getenv("YESNAS_UID") || uid > 0 && uid < 1000 && sealed(f[0], f[5])}
		// record only meaningful ones: accounts that can log in, administrators, and those equivalent to root
		if a.Login || a.Admin || a.UID == 0 {
			out = append(out, a)
		}
	}
	return out, nil
}

// sealed means a system software account has no password and no key, so it cannot log in, such as one created when a database was installed.
func sealed(name, home string) bool {
	for _, k := range []string{"authorized_keys", "authorized_keys2"} {
		if _, err := os.Lstat(filepath.Join(home, ".ssh", k)); err == nil {
			return false
		}
	}
	b, _ := os.ReadFile("/etc/shadow")
	for l := range strings.Lines(string(b)) {
		if f := strings.Split(l, ":"); len(f) > 1 && f[0] == name {
			return strings.HasPrefix(f[1], "!") || strings.HasPrefix(f[1], "*")
		}
	}
	return false
}

var ssUser = regexp.MustCompile(`users:\(\("([^"]+)",pid=(\d+)`)

// YesNAS and the services it manages -> their programs. Programs run from the web terminal also sit under yesnas-web, so check that the program matches.
var services = map[string][]string{
	"yesnas-web": {"yesnas"}, "yesnas-helper": {"yesnas-helper"}, "yesnas-ai": {"python"}, "yesnas-vm-": {"qemu-system-"}, "yesnas-net-": {"rclone"},
	"smbd": {"smbd"}, "nmbd": {"nmbd"}, "wsdd-server": {"python", "wsdd"}, "proftpd": {"proftpd"}, "ssh": {"sshd"}, "tailscaled": {"tailscaled"},
	"rpcbind": {"rpcbind", "systemd"}, "rpc-statd": {"rpc.statd"}, "nfs-mountd": {"rpc.mountd"}, "nfs-blkmap": {"blkmapd"}, "docker": {"dockerd", "docker-proxy"},
}

var unitName = regexp.MustCompile(`/([^/]+)\.(?:service|socket)\s*$`)

// ours says the process is YesNAS itself or a service it manages.
func ours(pid string) bool {
	cg, err := os.ReadFile("/proc/" + pid + "/cgroup")
	if err != nil {
		return false
	}
	m := unitName.FindStringSubmatch(string(cg))
	if m == nil {
		return false
	}
	exe, _ := os.Readlink("/proc/" + pid + "/exe")
	base := strings.TrimSuffix(filepath.Base(exe), " (deleted)")
	for unit, names := range services {
		if m[1] != unit && !(strings.HasSuffix(unit, "-") && strings.HasPrefix(m[1], unit)) {
			continue
		}
		// under yesnas-web the whole name must match; others may carry a version number, such as python3.12
		return slices.ContainsFunc(names, func(n string) bool { return base == n || unit != "yesnas-web" && strings.HasPrefix(base, n) })
	}
	return false
}

// listening is the TCP ports listening on addresses other than the local machine.
func listening(ctx context.Context) []Port {
	b, err := exec.CommandContext(ctx, "ss", "-ltnpH").Output()
	if err != nil {
		return nil
	}
	var out []Port
	for l := range strings.Lines(string(b)) {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		local := f[3]
		i := strings.LastIndex(local, ":")
		if i < 0 {
			continue
		}
		addr, port := local[:i], local[i+1:]
		if strings.HasPrefix(addr, "127.") || addr == "[::1]" || strings.Contains(addr, "%lo") || strings.HasPrefix(addr, "[fe80") {
			continue
		}
		n, _ := strconv.Atoi(port)
		p := Port{Proto: "tcp", Addr: strings.Trim(addr, "[]"), Port: n}
		if m := ssUser.FindStringSubmatch(l); m != nil {
			p.Proc, p.Ours = m[1], ours(m[2])
			if m[2] == "1" { // ports systemd waits on for SSH, NFS and so on
				p.Ours = n == 111 || slices.Contains(sshPorts(), n)
			}
		} else {
			p.Ours = n == 2049 // NFS is in the kernel
		}
		out = append(out, p)
	}
	return out
}

// common mining programs
var miners = []string{"xmrig", "xmr-stak", "kdevtmpfsi", "kinsing", "minerd", "cpuminer", "cgminer", "bfgminer", "nbminer", "lolminer", "phoenixminer", "ethminer", "srbminer", "t-rex", "nanominer", "teamredminer"}

var dockerID = regexp.MustCompile(`docker[-/]([0-9a-f]{12})`)

// suspects is the suspicious programs: those running from temporary folders and those that look like miners.
func suspects() []Proc {
	dirs, _ := os.ReadDir("/proc")
	var out []Proc
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		base := "/proc/" + d.Name()
		exe, err := os.Readlink(base + "/exe")
		if err != nil {
			continue // kernel thread
		}
		exe = strings.TrimSuffix(exe, " (deleted)")
		comm, _ := os.ReadFile(base + "/comm")
		name := strings.TrimSpace(string(comm))
		why := ""
		low := strings.ToLower(filepath.Base(exe))
		switch {
		case strings.HasPrefix(exe, "/tmp/") || strings.HasPrefix(exe, "/var/tmp/") || strings.HasPrefix(exe, "/dev/shm/"):
			why = "Runs from a temporary folder. Normal programs rarely do this; malware often does"
		case slices.ContainsFunc(miners, func(m string) bool { return strings.HasPrefix(low, m) || strings.HasPrefix(strings.ToLower(name), m) }):
			why = "Its name looks like a crypto miner, which keeps the CPU maxed out"
		}
		if why == "" {
			continue
		}
		p := Proc{PID: pid, Name: name, Exe: exe, Why: why}
		if cg, err := os.ReadFile(base + "/cgroup"); err == nil {
			if m := dockerID.FindStringSubmatch(string(cg)); m != nil {
				p.Box = m[1]
			}
		}
		out = append(out, p)
		if len(out) >= 50 {
			break
		}
	}
	return out
}

// sshPorts is the ports the system's SSH is waiting on.
func sshPorts() []int {
	var out []int
	b, _ := exec.Command("systemctl", "show", "ssh.socket", "-p", "Listen").Output()
	for l := range strings.Lines(string(b)) {
		addr, _, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(l, "Listen=")), " ")
		if _, port, err := net.SplitHostPort(addr); err == nil {
			n, _ := strconv.Atoi(port)
			out = append(out, n)
		}
	}
	return out
}
