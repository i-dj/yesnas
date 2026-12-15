// Package shares is the part of the root component that manages shared folders: Samba, NFS and the system accounts they use.
// The configuration is written in separate files, so shares the user wrote themselves are not affected.
package shares

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"yesnas/internal/own"
	"yesnas/internal/storage"
	"yesnas/internal/sys"
)

const (
	specFile    = "/var/lib/yesnas/shares.json"
	mainConf    = "/etc/samba/smb.conf"
	smbConf     = "/etc/samba/yesnas.conf"
	userMap     = "/etc/samba/yesnas-users.map"
	nfsConf     = "/etc/nfs.conf.d/yesnas.conf"
	exportsFile = "/etc/exports.d/yesnas.exports"
	header      = "# Managed by YesNAS. Do not edit by hand.\n"

	// System stands for the system drive; shares are placed under SystemRoot
	System     = "system"
	SystemRoot = "/data"
	// Root stands for a folder entered by its full path, anywhere on this machine; Dir is then relative to /
	Root = "root"

	recycleBin = RecycleBin
	recycleFor = 30 * 24 * time.Hour
)

// Spec is the desired state, sent whole by the web side.
type Spec struct {
	// Personal is the level that holds everyone's personal folders ("My Files"): in shares and SSH, others' folders are hidden, so each person sees only their own (User.Personal)
	Personal string  `json:"personal,omitempty"`
	Users    []User  `json:"users"`
	Shares   []Share `json:"shares"`
	Options  Options `json:"options"`
}

// Options are the file service settings; all false is the default and leaves the user's own configuration untouched.
type Options struct {
	Hidden  bool `json:"hidden"`  // not shown in Windows "Network"
	SMB3    bool `json:"smb3"`    // allow SMB 3 only
	Encrypt bool `json:"encrypt"` // SMB must be encrypted
	NFS4    bool `json:"nfs4"`    // allow NFS 4 only
	Async   bool `json:"async"`   // NFS replies before writing to disk
	Audit   bool `json:"audit"`   // ransomware protection: records who renamed and deleted files, and places decoy files
}

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	On    bool   `json:"on"`
	Admin bool   `json:"admin"`
	SSH   bool   `json:"ssh"` // can log in to the system with SSH
	// folders that can be browsed; after SSH login only these are visible (administrators are unrestricted)
	Folders []Folder `json:"folders,omitempty"`
	// own personal folder, empty if none; "My Files" in SMB
	Personal      string `json:"personal,omitempty"`
	PersonalWrite bool   `json:"personal_write,omitempty"`
}

type Share struct {
	Name    string   `json:"name"`
	Pool    string   `json:"pool"` // storage pool ID or System
	Dir     string   `json:"dir"`  // relative path in the storage pool
	SMB     bool     `json:"smb"`
	NFS     bool     `json:"nfs"`
	Hosts   []string `json:"hosts"` // NFS has no accounts, so only addresses can be restricted
	Recycle bool     `json:"recycle"`
	Read    []int64  `json:"read"`
	Write   []int64  `json:"write"`
}

// Status is the actual state; Ready is the users who already have a share password.
type Status struct {
	SMB       bool    `json:"smb"`
	NFS       bool    `json:"nfs"`
	Installed bool    `json:"installed"`
	Tunable   bool    `json:"tunable"` // the component supports Options
	Root      bool    `json:"root"`    // the component supports sharing a whole storage pool
	Ready     []int64 `json:"ready"`
	// each user's system account name, which SSH uses to log in
	Accounts map[int64]string `json:"accounts"`
	Usage    *Usage           `json:"usage,omitempty"` // only for the usage operation
}

type Request struct {
	Spec     *Spec  `json:"spec"`
	Pool     string `json:"pool"`
	Dir      string `json:"dir"`
	User     int64  `json:"user"`
	Password string `json:"password"`
	Keep     bool   `json:"keep"` // if a share password already exists, do not change it
	Service  string `json:"service"`
	On       bool   `json:"on"`
}

type Manager struct {
	UID, GID int
	mu       sync.Mutex
	spec     Spec
	paused   string // storage pool being unmounted
}

func New(uid, gid int) *Manager {
	m := &Manager{UID: uid, GID: gid}
	if b, err := os.ReadFile(specFile); err == nil {
		if err := json.Unmarshal(b, &m.spec); err != nil {
			slog.Error("shares", "err", err)
		}
	}
	// after the component is upgraded, redo the SSH restrictions from the saved settings, without waiting for the web side to change settings
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := sshView(ctx, m.spec.Users, m.spec.Personal, m.UID, m.GID); err != nil {
			slog.Error("ssh view", "err", err)
		}
	}()
	return m
}

func (m *Manager) Do(ctx context.Context, action string, r Request) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var err error
	switch action {
	case "status":
	case "usage": // ask every few seconds, check nothing else
		u, err := m.usage(ctx)
		return Status{Usage: u}, err
	case "apply":
		if r.Spec == nil {
			return Status{}, errors.New("Invalid request")
		}
		err = m.apply(ctx, *r.Spec)
	case "mkdir":
		err = m.mkdir(ctx, r.Pool, r.Dir)
	case "password":
		err = m.password(ctx, r)
	case "service":
		if err = service(ctx, r.Service, r.On); err == nil && r.Service == "SMB" {
			err = m.discovery(ctx)
		}
	default:
		err = errors.New("Unknown action")
	}
	if err != nil {
		return Status{}, err
	}
	return m.status(ctx), nil
}

// Pause stops the shares on a storage pool before it is unmounted, otherwise it stays busy; call Refresh afterwards.
func (m *Manager) Pause(ctx context.Context, pool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.ContainsFunc(m.spec.Shares, func(s Share) bool { return s.Pool == pool }) {
		return
	}
	m.paused = pool
	if err := m.render(ctx); err != nil {
		slog.Error("pause shares", "err", err)
	}
	for _, s := range m.spec.Shares {
		if s.Pool == pool {
			_ = exec.CommandContext(ctx, "smbcontrol", "smbd", "close-share", s.Name).Run()
		}
	}
	time.Sleep(500 * time.Millisecond)
}

// Refresh regenerates the configuration from the storage pools currently mounted; does nothing if nothing changed.
func (m *Manager) Refresh(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.paused = ""
	if len(m.spec.Users) == 0 { // never used yet
		return
	}
	if err := m.render(ctx); err != nil {
		slog.Error("shares", "err", err)
	}
}

// Run follows storage pool mount changes and empties the recycle bin once a day.
func (m *Manager) Run(ctx context.Context) {
	var cleaned time.Time
	m.mu.Lock()
	_ = m.discovery(ctx)
	m.mu.Unlock()
	for {
		m.Refresh(ctx)
		if time.Since(cleaned) > 24*time.Hour {
			cleaned = time.Now()
			m.clean(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

/* -- checks -- */

var (
	sharePattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]{0,39}$`)
	userPattern  = regexp.MustCompile(`^[^\s"=#;@+&!%\\][^"=#;%\\\x00-\x1f]{0,31}$`)
	reserved     = []string{"global", "homes", "printers", "print$", "ipc$", "netlogon", "sysvol"}
)

func (s Spec) check() error {
	ids := map[int64]bool{}
	for _, u := range s.Users {
		if u.ID <= 0 || !userPattern.MatchString(u.Name) {
			return fmt.Errorf("The user name %s can't be used to access shares", u.Name)
		}
		ids[u.ID] = true
	}
	taken := reserved
	if b, err := os.ReadFile(mainConf); err == nil {
		for _, old := range Manual(string(b)) {
			taken = append(slices.Clip(taken), strings.ToLower(old.Name))
		}
	}
	for _, x := range s.Shares {
		name := strings.ToLower(x.Name)
		if !sharePattern.MatchString(x.Name) || strings.TrimSpace(x.Name) != x.Name {
			return errors.New("Share names can only contain letters, numbers, spaces, and _ . -")
		}
		if slices.Contains(taken, name) {
			return fmt.Errorf("A share named %s already exists", x.Name)
		}
		taken = append(slices.Clip(taken), name)
		if err := checkPlace(x.Pool, x.Dir); err != nil {
			return err
		}
		if x.NFS && len(x.Hosts) == 0 {
			return errors.New("Enter the addresses allowed to access over NFS")
		}
		for _, h := range x.Hosts {
			if err := CheckHost(h); err != nil {
				return err
			}
		}
		for _, id := range slices.Concat(x.Read, x.Write) {
			if !ids[id] {
				return errors.New("The share includes users that don't exist")
			}
		}
	}
	return nil
}

// RecycleBin is the folder in a share that holds deleted files; how long they stay is counted from access time.
const RecycleBin = ".recycle"

// CheckHost checks an address NFS allows: an IP or a network range. NFS has no passwords and writes as the YesNAS user,
// so a range may be no wider than /16 for IPv4 or /48 for IPv6; 0.0.0.0/0 would let in the whole internet.
func CheckHost(s string) error {
	if p, err := netip.ParsePrefix(s); err == nil {
		bits, least := p.Bits(), 48
		if p.Addr().Is4() {
			least = 16
		} else if p.Addr().Is4In6() {
			bits, least = bits-96, 16
		}
		if bits < least {
			return fmt.Errorf("The address range %s is too wide for NFS. Enter single addresses, or a range no wider than /16 for IPv4 or /48 for IPv6.", s)
		}
		return nil
	}
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" && !a.IsUnspecified() {
		return nil
	}
	return fmt.Errorf("Invalid address: %s", s)
}

// checkPlace allows sharing a whole storage pool (dir empty); the system drive also holds other programs' data, so only folders inside it can be shared.
func checkPlace(pool, dir string) error {
	if pool == Root {
		return checkRoot(dir)
	}
	if dir == "" && pool != System {
		return nil
	}
	return checkDir(dir)
}

// closed are the top folders of the system's own files and programs, which can't be shared even by entering the path.
// Every share is reached as the YesNAS user, which can manage the whole system.
var closed = []string{"bin", "boot", "dev", "etc", "lib", "lib32", "lib64", "libx32", "lost+found", "proc", "root", "run", "sbin", "snap", "sys", "tmp", "usr", "var"}

// checkRoot allows a folder entered by its full path, outside the system's own folders.
func checkRoot(dir string) error {
	if err := checkDir(dir); err != nil {
		return err
	}
	top, _, _ := strings.Cut(dir, "/")
	if slices.Contains(closed, top) {
		return fmt.Errorf("/%s holds the system's own files and can't be shared", top)
	}
	return nil
}

// CheckRoot checks a folder entered by its full path (dir is relative to /). own are the folders of YesNAS itself:
// the YesNAS user's home and the program's folder; they, what is inside them, and the folders that contain them can't be shared.
func CheckRoot(dir string, own ...string) error {
	if err := checkRoot(dir); err != nil {
		return err
	}
	for _, o := range own {
		if o = strings.TrimPrefix(filepath.Clean(o), "/"); o == "" || o == "." {
			continue
		}
		if dir == o || strings.HasPrefix(dir, o+"/") || strings.HasPrefix(o, dir+"/") {
			return fmt.Errorf("/%s holds YesNAS's own files and can't be shared", dir)
		}
	}
	return nil
}

// CheckRootFolder checks an existing folder entered by its full path: where it really is, after following links, must also be allowed,
// and it must belong to a person (or the YesNAS user, owner), as folders shared in storage pools belong to the YesNAS user; folders of root and system programs can't be shared.
func CheckRootFolder(dir string, owner int, own ...string) error {
	if err := CheckRoot(dir, own...); err != nil {
		return err
	}
	path := "/" + dir
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("The folder %s doesn't exist", path)
	}
	i, err := os.Stat(real)
	if err != nil || !i.IsDir() {
		return fmt.Errorf("The folder %s doesn't exist", path)
	}
	if real != path && CheckRoot(strings.TrimPrefix(real, "/"), own...) != nil {
		return fmt.Errorf("%s leads to %s, which can't be shared", path, real)
	}
	if o := uid(i); o != owner && (o < 1000 || o >= 60000) {
		return fmt.Errorf("The folder %s belongs to the system and can't be shared. Choose a folder that belongs to a user.", path)
	}
	return nil
}

// Own are the folders of YesNAS itself for the user uid: its home and the folder of the running program.
func Own(uid int) []string {
	var out []string
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil && u.HomeDir != "" {
		out = append(out, u.HomeDir)
	}
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Dir(exe))
	}
	return out
}

func checkDir(dir string) error {
	if dir == "" || !filepath.IsLocal(dir) || filepath.Clean(dir) != dir || dir == "." {
		return errors.New("Choose a folder in a storage pool")
	}
	for seg := range strings.SplitSeq(dir, "/") {
		if strings.HasPrefix(seg, ".") || strings.TrimSpace(seg) != seg || strings.ContainsAny(seg, "\\:*?\"<>|%#;") || strings.ContainsFunc(seg, func(r rune) bool { return r < ' ' }) {
			return fmt.Errorf("The folder name %s can't be used for a share", seg)
		}
	}
	return nil
}

/* -- changes -- */

func (m *Manager) apply(ctx context.Context, next Spec) error {
	if _, err := os.Stat(mainConf); err != nil {
		return errors.New("Samba isn't installed. Run the helper install command again.")
	}
	if err := next.check(); err != nil {
		return err
	}
	old := m.spec
	for _, s := range next.Shares {
		if !slices.ContainsFunc(old.Shares, func(o Share) bool { return o.Pool == s.Pool && o.Dir == s.Dir }) {
			if err := m.mkdir(ctx, s.Pool, s.Dir); err != nil {
				return err
			}
		}
	}
	for _, u := range next.Users {
		if err := account(ctx, u); err != nil {
			return err
		}
	}
	m.spec = next
	err := m.render(ctx)
	if err == nil && old.Options.Hidden != next.Options.Hidden {
		err = m.discovery(ctx)
	}
	if err != nil {
		m.spec = old
		return err
	}
	b, _ := json.Marshal(next)
	if err := write(specFile, string(b), 0o600); err != nil {
		return err
	}
	for _, s := range old.Shares {
		if !slices.ContainsFunc(next.Shares, func(n Share) bool { return n.Name == s.Name && n.Pool == s.Pool && n.Dir == s.Dir && n.SMB }) {
			_ = exec.CommandContext(ctx, "smbcontrol", "smbd", "close-share", s.Name).Run()
		}
	}
	prune(ctx, next.Users)
	if err := denySSH(ctx, next.Users); err != nil {
		slog.Error("deny ssh", "err", err)
	}
	if err := sshView(ctx, next.Users, next.Personal, m.UID, m.GID); err != nil {
		slog.Error("ssh view", "err", err)
	}
	return nil
}

// root is the current mount directory of the storage pool, empty when not mounted.
func roots(ctx context.Context) (map[string]string, error) {
	out, err := storage.Mounted(ctx)
	if err != nil {
		return nil, err
	}
	out[System] = SystemRoot
	out[Root] = "/"
	return out, nil
}

// mkdir creates the folder to share; an existing folder must belong to the user running YesNAS, so system files are not shared out.
func (m *Manager) mkdir(ctx context.Context, pool, dir string) error {
	if err := checkPlace(pool, dir); err != nil {
		return err
	}
	all, err := roots(ctx)
	if err != nil {
		return err
	}
	base := all[pool]
	if base == "" {
		return errors.New("The pool isn't mounted")
	}
	if pool == Root {
		// a folder entered by path must already exist; Samba reaches it as the YesNAS user, so only what that user may read or write is shared
		return CheckRootFolder(dir, m.UID) // YesNAS folders are refused when a share is created on the web side; shares made before stay usable
	}
	if pool == System {
		if err := os.MkdirAll(base, 0o755); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	at := ""
	for seg := range strings.FieldsFuncSeq(dir, func(r rune) bool { return r == '/' }) {
		at = filepath.Join(at, seg)
		err := root.Mkdir(at, 0o775)
		if err == nil {
			err = root.Lchown(at, m.UID, m.GID)
		}
		if err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if i, err := root.Lstat(at); err != nil || !i.IsDir() {
			return fmt.Errorf("%s isn't a folder", at)
		}
	}
	i, err := root.Stat(cmp.Or(dir, "."))
	if err != nil {
		return err
	}
	if uid(i) != m.UID {
		return fmt.Errorf("The folder %s belongs to another program and can't be shared. Choose another or create a new one.", filepath.Join(base, dir))
	}
	return nil
}

func (m *Manager) password(ctx context.Context, r Request) error {
	at := slices.IndexFunc(m.spec.Users, func(u User) bool { return u.ID == r.User })
	if at < 0 || r.Password == "" || strings.ContainsAny(r.Password, "\r\n\x00") {
		return errors.New("Incorrect user or password")
	}
	name := m.spec.Users[at].account()
	if r.Keep && slices.Contains(samba(ctx), name) {
		// when logging in to the web page, also match the system password, so SSH can use the same password
		if u := m.spec.Users[at]; u.linked() == "" && u.SSH || Owner(u.linked()) {
			return systemPassword(ctx, name, r.Password)
		}
		return nil
	}
	cmd := exec.CommandContext(ctx, "smbpasswd", "-a", "-s", name)
	cmd.Stdin = strings.NewReader(r.Password + "\n" + r.Password + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		slog.Error("smbpasswd", "user", name, "err", err, "out", string(out))
		return errors.New("Couldn't set the share password")
	}
	if u := m.spec.Users[at]; u.linked() == "" || Owner(u.linked()) {
		if err := systemPassword(ctx, name, r.Password); err != nil {
			return err
		}
	}
	return account(ctx, m.spec.Users[at])
}

var units = map[string]string{"SMB": "smbd.service", "NFS": "nfs-server.service"}

func service(ctx context.Context, name string, on bool) error {
	unit := units[name]
	if unit == "" {
		return errors.New("Unknown service")
	}
	verb := "disable"
	if on {
		verb = "enable"
	}
	return sys.Run(ctx, "systemctl", verb, "--now", unit)
}

// discovery makes this NAS visible in Windows "Network": switched on and off together with SMB.
func (m *Manager) discovery(ctx context.Context) error {
	const unit = "wsdd-server.service"
	if exec.CommandContext(ctx, "systemctl", "cat", unit).Run() != nil {
		return nil // not installed
	}
	verb := "disable"
	if !m.spec.Options.Hidden && exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", units["SMB"]).Run() == nil {
		verb = "enable"
	}
	return sys.Run(ctx, "systemctl", verb, "--now", unit)
}

func (m *Manager) status(ctx context.Context) Status {
	active := func(unit string) bool {
		return exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", unit).Run() == nil
	}
	_, err := os.Stat(mainConf)
	st := Status{SMB: active(units["SMB"]), NFS: active(units["NFS"]), Installed: err == nil, Tunable: true, Root: true, Ready: []int64{}, Accounts: map[int64]string{}}
	known := samba(ctx)
	for _, u := range m.spec.Users {
		st.Accounts[u.ID] = u.account()
		if slices.Contains(known, u.account()) {
			st.Ready = append(st.Ready, u.ID)
		}
	}
	return st
}

/* -- system accounts -- */

var ours = regexp.MustCompile(`^nas-\d+$`)

// linuxName is a name usable for a system account; when the web user name fits, the system account has that name, and SSH logs in with it
var linuxName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// sysNames are names tied to system permissions, not given to user accounts
var sysNames = []string{"root", "admin", "administrator", "sudo", "wheel", "adm", "staff", "daemon", "bin", "sys", "nobody", "nogroup", "users", "docker", "lxd", "libvirt", "kvm", "disk", "shadow"}

// usersGroup is the group shared by the accounts this program creates; no same-named group is created for each account
const usersGroup = "yesnas-users"

// marker is written in the system account's description to remember which user it belongs to, so it is recognized after a rename
func marker(id int64) string { return "yesnas-" + strconv.FormatInt(id, 10) }

// NameFree checks whether a web user name can be used as a system account name; id 0 means a new user.
// Not allowed: system-reserved names, and accounts or groups already in the system (except real-person accounts, which are used directly), so it does not fall back to a numbered account and mismatch the SSH login name.
func NameFree(name string, id int64) error {
	n := strings.ToLower(name)
	taken := fmt.Errorf("%s is a name the system already uses. Choose another name.", name)
	if ours.MatchString(n) || slices.Contains(sysNames, n) {
		return taken
	}
	if (User{Name: name}).linked() != "" {
		return nil
	}
	x, err := user.Lookup(n)
	mine := err == nil && x.Name == marker(id) && id != 0
	if err == nil && !mine {
		return taken
	}
	if _, err := user.LookupGroup(n); err == nil && !mine {
		return taken
	}
	return nil
}

// linked returns the real-person system account with the same name: it is used directly, and the original share password and manually configured shares stay valid.
func (u User) linked() string {
	if x, err := user.Lookup(strings.ToLower(u.Name)); err == nil && !ours.MatchString(x.Username) && !strings.HasPrefix(x.Name, "yesnas-") {
		if id, _ := strconv.Atoi(x.Uid); id >= 1000 && id < 60000 {
			return x.Username
		}
	}
	return ""
}

// account is the system account for a user: same as the web user name (lowercase); a numbered one is used when the user name is Chinese or clashes with a system account.
func (u User) account() string {
	if x := u.linked(); x != "" {
		return x
	}
	if n := strings.ToLower(u.Name); linuxName.MatchString(n) && !ours.MatchString(n) && !slices.Contains(sysNames, n) {
		// a group with the same name is not used either: group names relate to permissions, e.g. members of the admin group can use sudo
		_, group := user.LookupGroup(n)
		if x, err := user.Lookup(n); err != nil && group != nil || err == nil && x.Name == marker(u.ID) {
			return n
		}
	}
	return "nas-" + strconv.FormatInt(u.ID, 10)
}

// passwd reads /etc/passwd, splitting each line into 7 fields.
func passwd() (out [][]string) {
	b, _ := os.ReadFile("/etc/passwd")
	for l := range strings.Lines(string(b)) {
		if f := strings.Split(strings.TrimSpace(l), ":"); len(f) == 7 {
			out = append(out, f)
		}
	}
	return out
}

// mine means the account was created by this program: the description has the marker, or it was created by number earlier.
func mine(f []string) bool {
	return strings.HasPrefix(f[4], "yesnas-") || ours.MatchString(f[0]) && f[4] == "" && f[5] == "/nonexistent"
}

// current finds the user's current system account, which may still be the one from before a rename.
func current(id int64) []string {
	for _, f := range passwd() {
		if f[4] == marker(id) || f[0] == "nas-"+strconv.FormatInt(id, 10) && mine(f) {
			return f
		}
	}
	return nil
}

// account creates the system account, renames it when the user is renamed, allows or denies system login per SSH permission, and switches its share password on or off per whether the user is enabled.
func account(ctx context.Context, u User) error {
	if x := u.linked(); x != "" {
		// other real-person accounts on a server keep the rights the server gave them
		if Owner(x) {
			return sudo(ctx, x, u.Admin && u.On, false)
		}
		return nil
	}
	name := u.account()
	switch cur := current(u.ID); {
	case cur == nil:
		if _, err := user.LookupGroup(usersGroup); err != nil {
			if err := sys.Run(ctx, "groupadd", "--system", usersGroup); err != nil {
				return err
			}
		}
		if err := sys.Run(ctx, "useradd", "--system", "--no-create-home", "--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", "--no-user-group", "--gid", usersGroup, "--comment", marker(u.ID), name); err != nil {
			return err
		}
	case cur[0] != name:
		if err := rename(ctx, cur, name); err != nil {
			return err
		}
		fallthrough
	case cur[4] != marker(u.ID):
		if err := sys.Run(ctx, "usermod", "--comment", marker(u.ID), name); err != nil {
			return err
		}
	}
	if err := shell(ctx, u, name); err != nil {
		return err
	}
	if err := sudo(ctx, name, u.Admin && u.On, true); err != nil {
		return err
	}
	if !slices.Contains(samba(ctx), name) {
		return nil
	}
	flag := "-d"
	if u.On {
		flag = "-e"
	}
	return sys.Run(ctx, "smbpasswd", flag, name)
}

// rename renames a system account; the numeric ID is unchanged, so file owners stay the same; the home directory and share password move along. The group is not renamed, to avoid clashing with a privileged group.
func rename(ctx context.Context, cur []string, name string) error {
	old := cur[0]
	pass, _ := exec.CommandContext(ctx, "pdbedit", "-L", "-w", "-u", old).Output()
	args := []string{"--login", name}
	if cur[5] != "/nonexistent" {
		// if the new home directory already exists (left over from an earlier rename), move it aside first, otherwise usermod refuses to move
		if dst := "/home/" + name; dst != cur[5] {
			if _, err := os.Stat(dst); err == nil {
				aside := dst + ".old-" + time.Now().Format("20060102-150405")
				if err := os.Rename(dst, aside); err != nil {
					return err
				}
				slog.Warn("moved old home aside", "from", dst, "to", aside)
			}
		}
		args = append(args, "--home", "/home/"+name, "--move-home")
	}
	// an account still in use (SSH not logged out, share still connected) cannot be renamed: make it log out first; after the rename, log in with the new name
	logout(ctx, old)
	if err := sys.Run(ctx, "usermod", append(args, old)...); err != nil {
		return err
	}
	// the share password is stored by name; export it, change the name and import it; if that fails it is filled in at the next web login
	if line, ok := strings.CutPrefix(strings.TrimSpace(string(pass)), old+":"); ok {
		tmp, err := os.CreateTemp("", "yesnas-pass-*")
		if err == nil {
			defer os.Remove(tmp.Name())
			_, _ = tmp.WriteString(name + ":" + line + "\n")
			_ = tmp.Close()
			if out, err := exec.CommandContext(ctx, "pdbedit", "-i", "smbpasswd:"+tmp.Name()).CombinedOutput(); err != nil {
				slog.Error("move share password", "from", old, "to", name, "err", err, "out", string(out))
			}
		}
	}
	_ = exec.CommandContext(ctx, "pdbedit", "-x", "-u", old).Run()
	return nil
}

// logout ends the account's login and its programs, waiting a few seconds at most.
func logout(ctx context.Context, name string) {
	_ = exec.CommandContext(ctx, "loginctl", "terminate-user", name).Run()
	u, err := user.Lookup(name)
	if err != nil {
		return
	}
	for i := range 20 {
		pids := processes("/proc", "/", u.Uid)
		if len(pids) == 0 {
			return
		}
		if i == 10 {
			for _, pid := range pids {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// processes lists the account's processes. A container may run its programs under the same number without them being
// this account's (999 is common both for the first account here and for databases in containers), so those with another
// root directory are left alone, the same ones usermod and userdel leave out when they check whether an account is in use.
func processes(proc, root, uid string) []int {
	here, err := os.Stat(root)
	if err != nil {
		return nil
	}
	entries, _ := os.ReadDir(proc)
	var out []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join(proc, e.Name())
		if there, err := os.Stat(filepath.Join(dir, "root")); err != nil || !os.SameFile(here, there) {
			continue
		}
		status, err := os.ReadFile(filepath.Join(dir, "status"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(status), "\n") {
			// real, effective, saved and file system user
			if ids, ok := strings.CutPrefix(line, "Uid:"); ok && slices.Contains(strings.Fields(ids), uid) {
				out = append(out, pid)
			}
		}
	}
	return out
}

// prune deletes system accounts that no longer have a user; only those this program created.
func prune(ctx context.Context, users []User) {
	for _, f := range passwd() {
		name := f[0]
		if !mine(f) || slices.ContainsFunc(users, func(u User) bool { return u.account() == name }) {
			continue
		}
		_ = exec.CommandContext(ctx, "smbpasswd", "-x", name).Run()
		if err := sys.Run(ctx, "userdel", name); err != nil {
			slog.Error("remove account", "name", name, "err", err)
		}
	}
}

// samba lists the system accounts that have a share password.
func samba(ctx context.Context) (out []string) {
	b, _ := exec.CommandContext(ctx, "pdbedit", "-L").Output()
	for l := range strings.Lines(string(b)) {
		name, _, _ := strings.Cut(l, ":")
		out = append(out, name)
	}
	return out
}

/* -- recycle bin -- */

func (m *Manager) clean(ctx context.Context) {
	m.mu.Lock()
	list := slices.Clone(m.spec.Shares)
	m.mu.Unlock()
	all, err := roots(ctx)
	if err != nil {
		return
	}
	for _, s := range list {
		if base := all[s.Pool]; base != "" && s.Recycle {
			sweep(filepath.Join(base, s.Dir, recycleBin), time.Now().Add(-recycleFor))
		}
	}
}

// sweep deletes files and empty folders put in before before; it does not follow links to the outside.
func sweep(dir string, before time.Time) {
	if i, err := os.Lstat(dir); err != nil || !i.IsDir() {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	var walk func(string)
	walk = func(at string) {
		d, err := root.Open(at)
		if err != nil {
			return
		}
		list, _ := d.ReadDir(-1)
		d.Close()
		for _, e := range list {
			p := filepath.Join(at, e.Name())
			i, err := root.Lstat(p)
			if err != nil {
				continue
			}
			if i.IsDir() {
				walk(p)
				if i.ModTime().Before(before) {
					_ = root.Remove(p) // only empty ones can be removed
				}
			} else if atime(i).Before(before) {
				_ = root.Remove(p)
			}
		}
	}
	walk(".")
}

func write(path, text string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", []byte(text), mode); err != nil {
		return err
	}
	defer own.Wrote(path)
	return os.Rename(path+".new", path)
}
