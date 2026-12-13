// Package netfs mounts remote shares under /mnt: SMB and NFS are mounted by the kernel, and WebDAV, FTP, SFTP, S3 and cloud drives use rclone.
//
// Manager runs in the root component, and passwords are stored only in its directory; Service is on the web side and only forwards requests.
package netfs

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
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
	dataDir  = "/var/lib/yesnas/net"
	cacheDir = "/var/cache/yesnas/rclone"
	patience = 25 * time.Second
)

type Mount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // smb nfs webdav ftp sftp s3 drive onedrive dropbox
	Host     string `json:"host"` // for webdav and s3 it is a URL
	Port     int    `json:"port"` // 0 means default
	Path     string `json:"path"`
	User     string `json:"user"`
	Auth     string `json:"auth"` // sftp login method: empty is password, key is YesNAS's key, own is an imported private key
	Mount    string `json:"mount"`
	ReadOnly bool   `json:"readonly"`
	Auto     bool   `json:"auto"`

	// Below is the current state
	Status string `json:"status"` // on off error
	Error  string `json:"error"`
	Total  uint64 `json:"total"` // 0 means the server did not report
	Used   uint64 `json:"used"`
	Free   uint64 `json:"free"`
}

// saved is what is saved on this machine; On is the desired state, and it keeps retrying if it cannot connect.
type saved struct {
	Mount
	Pass string `json:"pass"`          // when Auth is own, it is the private key's password
	Key  string `json:"key,omitempty"` // private key; for a cloud drive, the login information
	On   bool   `json:"on"`
}

type Request struct {
	Mount
	Pass string `json:"pass"` // leave empty when modifying to keep it unchanged
	Key  string `json:"key,omitempty"`
}

type Reply struct {
	Mounts []Mount  `json:"mounts"`
	Dirs   []string `json:"dirs,omitempty"`   // only for the dirs operation
	Files  []string `json:"files,omitempty"`  // files inside, for people to see only
	More   int      `json:"more,omitempty"`   // number of files not listed
	Hidden []string `json:"hidden,omitempty"` // dirs and files above that are hidden: dot names and ransomware decoys
	Public string   `json:"public,omitempty"` // only for the pubkey operation
	Config string   `json:"config,omitempty"` // only for the config operation: rclone's config, which must not be sent to the browser
	Key    string   `json:"key,omitempty"`    // private key, written as keyMark in the config
	Root   string   `json:"root,omitempty"`
}

type Manager struct {
	UID, GID int
	op       sync.Mutex // only one change at a time, which may wait a long time for the server
	keys     sync.Mutex // while generating a key
	mu       sync.Mutex // protects the items below
	list     []*saved
	probing  map[string]time.Time // querying capacity hangs when disconnected; no new query is started until the previous returns
	tried    map[string]time.Time
}

func New(uid, gid int) *Manager {
	m := &Manager{UID: uid, GID: gid, probing: map[string]time.Time{}, tried: map[string]time.Time{}}
	if b, err := os.ReadFile(filepath.Join(dataDir, "mounts.json")); err == nil {
		if err := json.Unmarshal(b, &m.list); err != nil {
			slog.Error("net mounts", "err", err)
		}
	}
	for _, x := range m.list { // it may be right after boot, or only a component restart
		x.On = x.Auto || mounted(x.Mount.Mount)
		x.Status = "off"
	}
	return m
}

func (m *Manager) save() error {
	b, err := json.Marshal(m.list)
	if err == nil {
		err = os.MkdirAll(dataDir, 0o700)
	}
	p := filepath.Join(dataDir, "mounts.json")
	if err == nil {
		err = os.WriteFile(p+".new", b, 0o600)
	}
	if err == nil {
		err = os.Rename(p+".new", p)
	}
	return err
}

func (m *Manager) List() Reply {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Reply{Mounts: []Mount{}}
	for _, x := range m.list {
		out.Mounts = append(out.Mounts, x.Mount)
	}
	return out
}

func (m *Manager) find(id string) *saved {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.list {
		if x.ID == id {
			return x
		}
	}
	return nil
}

func (m *Manager) Do(ctx context.Context, action string, r Request) (Reply, error) {
	if action == "list" {
		return m.List(), nil
	}
	if action == "pubkey" {
		m.keys.Lock()
		defer m.keys.Unlock()
		key, err := publicKey(ctx)
		return Reply{Mounts: []Mount{}, Public: key}, err
	}
	m.op.Lock()
	defer m.op.Unlock()
	old := m.find(r.ID)
	if old == nil && (r.ID != "" || action != "test" && action != "save" && action != "dirs") {
		return Reply{}, errors.New("Network storage not found. Refresh the page.")
	}
	var err error
	switch action {
	case "test", "save", "dirs":
		next := &saved{Mount: r.Mount, Pass: r.Pass, Key: r.Key, On: true}
		if old != nil {
			if err := next.inherit(old); err != nil {
				return Reply{}, err
			}
		}
		if action == "dirs" {
			if err = next.valid(false); err != nil {
				break
			}
			out, err := m.browse(ctx, next)
			out.Mounts = []Mount{}
			return out, err
		}
		if err = next.check(action == "save"); err != nil {
			break
		}
		if action == "test" {
			err = m.test(ctx, next)
			break
		}
		err = m.put(ctx, old, next)
	case "config":
		if old.kernel() || old.ReadOnly {
			return Reply{}, errors.New("Can't upload directly to this network storage")
		}
		return old.credentials(ctx)
	case "on":
		if err = m.connect(ctx, old); err == nil {
			m.set(old, true, "on", "")
		}
	case "reset": // the web page found it stuck while reading or writing
		if old.On {
			m.reset(ctx, old)
			m.set(old, true, "error", "The server isn't responding")
		}
	case "off":
		if err = m.disconnect(ctx, old); err == nil {
			m.set(old, false, "off", "")
		}
	case "remove":
		if err = m.disconnect(ctx, old); err == nil {
			_ = os.Remove(old.conf())
			_ = os.Remove(old.keyFile())
			_ = os.RemoveAll(filepath.Join(cacheDir, old.ID))
			m.mu.Lock()
			m.list = slices.DeleteFunc(m.list, func(x *saved) bool { return x == old })
			err = m.save()
			m.mu.Unlock()
		}
	default:
		err = errors.New("Unknown action")
	}
	if err != nil {
		return Reply{}, err
	}
	return m.List(), nil
}

func (m *Manager) set(x *saved, on bool, status, why string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := x.On != on
	x.On, x.Status, x.Error = on, status, why
	if status != "on" {
		x.Total, x.Used, x.Free = 0, 0, 0
	}
	if changed {
		_ = m.save()
	}
	if status == "on" {
		go m.probe(x)
	}
}

// put saves and connects. If it cannot connect after the change, it goes back to the original.
func (m *Manager) put(ctx context.Context, old, next *saved) error {
	m.mu.Lock()
	for _, x := range m.list {
		if x != old && (x.Mount.Mount == next.Mount.Mount || x.Name == next.Name) {
			m.mu.Unlock()
			return fmt.Errorf("The name or mount point is the same as %s", x.Name)
		}
	}
	m.mu.Unlock()
	if old == nil {
		next.ID = strings.ToLower(rand.Text()[:10])
	} else if err := m.disconnect(ctx, old); err != nil {
		return err
	}
	wanted := old == nil || old.On
	next.On, next.Status = wanted, "off"
	if wanted {
		if err := m.connect(ctx, next); err != nil {
			if old != nil {
				_ = m.connect(ctx, old)
			} else {
				_ = os.Remove(next.conf())
				_ = os.Remove(next.keyFile())
			}
			return err
		}
		next.Status = "on"
	}
	m.mu.Lock()
	if i := slices.Index(m.list, old); i >= 0 {
		m.list[i] = next
	} else {
		m.list = append(m.list, next)
	}
	err := m.save()
	m.mu.Unlock()
	if wanted {
		go m.probe(next)
	}
	return err
}

/* —— checks —— */

var (
	hostPattern  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,252}[A-Za-z0-9])?$`)
	mountPattern = regexp.MustCompile(`^/mnt/[\p{L}\p{N}][\p{L}\p{N}._-]{0,60}$`)
)

func (x *saved) check(full bool) error {
	if err := x.valid(full); err != nil {
		return err
	}
	if (x.Kind == "smb" || x.Kind == "s3") && x.Path == "" {
		return errors.New("Choose a shared folder or bucket")
	}
	return nil
}

// valid does not require a path; there is none yet when choosing a folder.
func (x *saved) valid(full bool) error {
	x.Name, x.Host, x.Path = strings.TrimSpace(x.Name), strings.TrimSpace(x.Host), strings.TrimSpace(x.Path)
	x.Status, x.Error, x.Total, x.Used, x.Free = "", "", 0, 0, 0
	for _, s := range []string{x.Name, x.Host, x.Path, x.User, x.Pass} {
		if strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f }) || len(s) > 1000 {
			return errors.New("Contains unsupported characters")
		}
	}
	if full && (x.Name == "" || len([]rune(x.Name)) > 60) {
		return errors.New("Name must be 1–60 characters")
	}
	if full && !mountPattern.MatchString(x.Mount.Mount) {
		return errors.New("The mount point must be under /mnt/, for example /mnt/office")
	}
	if x.Port < 0 || x.Port > 65535 {
		return errors.New("Invalid port")
	}
	if x.Kind != "sftp" {
		x.Auth = ""
	}
	switch {
	case x.cloud():
		if _, err := readLogin(x.Key); err != nil {
			return err
		}
		x.Host, x.User, x.Pass, x.Port = "", "", "", 0
	case x.Auth == "" || x.Auth == "key":
		x.Key = ""
	case x.Auth == "own":
		if err := checkKey(x.Key); err != nil {
			return err
		}
	default:
		return errors.New("This sign-in method isn't supported")
	}
	switch x.Kind {
	case "drive", "onedrive", "dropbox":
	case "smb", "nfs", "ftp", "sftp":
		if !hostPattern.MatchString(x.Host) {
			return errors.New("Invalid server address. Enter only a domain or IP address.")
		}
	case "webdav", "s3":
		u, err := url.Parse(x.Host)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil {
			return errors.New("The address must start with https:// or http://")
		}
	default:
		return errors.New("This type isn't supported")
	}
	switch x.Kind {
	case "smb":
		x.Path = strings.Trim(strings.ReplaceAll(x.Path, `\`, "/"), "/")
		if strings.ContainsAny(x.User, ",") {
			return errors.New("User names can't contain commas")
		}
	case "nfs":
		x.Path = "/" + strings.Trim(x.Path, "/")
	case "s3", "drive", "onedrive", "dropbox":
		x.Path = strings.Trim(x.Path, "/")
	}
	if slices.Contains(strings.Split(x.Path, "/"), "..") {
		return errors.New("Invalid path")
	}
	return nil
}

/* —— kernel mounts —— */

func (x *saved) kernel() bool { return x.Kind == "smb" || x.Kind == "nfs" }

// account splits "domain\user".
func (x *saved) account() (user, domain string) {
	if d, u, ok := strings.Cut(strings.ReplaceAll(x.User, `\`, "/"), "/"); ok {
		return u, d
	}
	return x.User, ""
}

func (m *Manager) kernelMount(ctx context.Context, x *saved, dir string, readonly bool) error {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	opt := "nosuid,nodev,soft"
	if readonly {
		opt += ",ro"
	}
	var cmd *exec.Cmd
	if x.Kind == "nfs" {
		opt += ",timeo=100,retrans=2,retry=0"
		cmd = exec.CommandContext(ctx, "mount.nfs", x.Host+":"+x.Path, dir, "-o", opt)
	} else {
		opt += fmt.Sprintf(",uid=%d,gid=%d,forceuid,forcegid,file_mode=0664,dir_mode=0775,iocharset=utf8", m.UID, m.GID)
		user, domain := x.account()
		if user == "" {
			opt += ",guest"
		} else {
			opt += ",username=" + user
		}
		if domain != "" {
			opt += ",domain=" + domain
		}
		cmd = exec.CommandContext(ctx, "mount.cifs", "//"+x.Host+"/"+x.Path, dir, "-o", opt)
		cmd.Env = append(os.Environ(), "PASSWD="+x.Pass) // does not appear on the command line
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return errors.New("The server isn't responding")
	}
	if err != nil {
		slog.Warn("mount", "kind", x.Kind, "host", x.Host, "out", string(out))
		return reason(string(out))
	}
	return nil
}

// reason translates common failures into understandable words.
func reason(out string) error {
	has := func(list ...string) bool {
		return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(strings.ToLower(out), strings.ToLower(s)) })
	}
	switch {
	case has("server misbehaving", "network is unreachable"): // no network when fetching the token; the login has not expired
		return errors.New("Can't connect to the server. Check the address and network.")
	case has("invalid_grant", "empty token", "couldn't fetch token", "expired_access_token", "invalid_access_token"):
		return errors.New("The cloud drive sign-in is no longer valid. Edit it and sign in again.")
	case has("quota exceeded", "rate_limit", "rateLimit", "too_many_requests", "serviceNotAvailable", "service unavailable"):
		return errBusy
	case has("error(13)", "logon failure", "logon_failure", "access_denied", "401", "403", "530 ", "unable to authenticate", "unexpected message type 51", "InvalidAccessKeyId", "SignatureDoesNotMatch"):
		return errors.New("Incorrect account or password, or no permission")
	case has("access denied by server", "not permitted"):
		return errors.New("The server doesn't allow access from this NAS")
	case has("error(2)", "no such file", "404", "directory not found", "NoSuchBucket"):
		return errors.New("This folder doesn't exist on the server")
	case has("error(6)", "bad network name"):
		return errors.New("This share doesn't exist on the server")
	case has("could not resolve", "resolve address", "name or service not known", "no such host", "NT_STATUS_UNSUCCESSFUL", "NT_STATUS_NOT_FOUND"):
		return errors.New("Server not found. Check the address.")
	case has("error(111)", "error(113)", "error(115)", "error(112)", "refused", "no route", "timed out", "timeout", "unreachable"):
		return errors.New("Can't connect to the server. Check the address and network.")
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := lines[len(lines)-1]
	if strings.HasPrefix(last, "Refer to") && len(lines) > 1 {
		last = lines[0]
	}
	return errors.New(cmp.Or(last, "Connection failed"))
}

/* —— rclone —— */

func (x *saved) conf() string    { return filepath.Join(dataDir, x.ID+".conf") }
func (x *saved) keyFile() string { return filepath.Join(dataDir, x.ID+".key") }
func (x *saved) unit() string    { return "yesnas-net-" + x.ID + ".service" }
func (x *saved) remote() string  { return "r:" + x.Path }

// config generates the rclone config; an imported private key is written to keyFile.
func (x *saved) config(ctx context.Context, keyFile string) (string, error) {
	if x.cloud() {
		return x.cloudConfig()
	}
	secret := ""
	if x.Pass != "" && x.Kind != "s3" {
		cmd := exec.CommandContext(ctx, "rclone", "obscure", "-")
		cmd.Stdin = strings.NewReader(x.Pass)
		out, err := cmd.Output()
		if err != nil {
			return "", errors.New("rclone isn't installed. Run the helper install command again.")
		}
		secret = strings.TrimSpace(string(out))
	}
	kv := [][2]string{}
	add := func(k, v string) {
		if v != "" {
			kv = append(kv, [2]string{k, v})
		}
	}
	switch x.Kind {
	case "webdav":
		add("type", "webdav")
		add("url", x.Host)
		add("vendor", "other")
	case "s3":
		add("type", "s3")
		add("provider", "Other")
		add("endpoint", x.Host)
		add("access_key_id", x.User)
		add("secret_access_key", x.Pass)
	default:
		add("type", x.Kind)
		add("host", x.Host)
		if x.Port > 0 {
			add("port", strconv.Itoa(x.Port))
		}
	}
	switch {
	case x.Kind == "s3":
	case x.Auth == "":
		add("user", x.User)
		add("pass", secret)
	case x.Auth == "key":
		add("user", x.User)
		if _, err := publicKey(ctx); err != nil {
			return "", err
		}
		add("key_file", ownKey())
	default:
		add("user", x.User)
		if err := os.WriteFile(keyFile, []byte(strings.TrimSpace(strings.ReplaceAll(x.Key, "\r", ""))+"\n"), 0o600); err != nil {
			return "", err
		}
		add("key_file", keyFile)
		add("key_file_pass", secret)
	}
	b := strings.Builder{}
	b.WriteString("[r]\n")
	for _, p := range kv {
		b.WriteString(p[0] + " = " + p[1] + "\n")
	}
	return b.String(), nil
}

const keyMark = "YESNAS-KEY-FILE"

// credentials is the account used for backups. Backups run in the web process, which can only read and write its own files, so the account must be handed to it.
func (x *saved) credentials(ctx context.Context) (Reply, error) {
	text, err := x.config(ctx, x.keyFile())
	out := Reply{Mounts: []Mount{}, Root: x.remote()}
	if err == nil && x.Auth != "" {
		file := x.keyFile()
		if x.Auth == "key" {
			file = ownKey()
		}
		var b []byte
		b, err = os.ReadFile(file)
		out.Key, text = string(b), strings.Replace(text, "key_file = "+file+"\n", "key_file = "+keyMark+"\n", 1)
	}
	out.Config = text
	return out, err
}

// try lists a directory once to confirm the address and password are both right; rclone does not check when mounting.
func (x *saved) try(ctx context.Context, conf string) error {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	out, err := exec.CommandContext(ctx, "rclone", "lsf", x.remote(), "--config", conf, "--max-depth", "1", "--contimeout", "8s", "--timeout", "12s", "--retries", "1", "--low-level-retries", "1").CombinedOutput()
	if ctx.Err() != nil {
		return errors.New("The server isn't responding")
	}
	if err != nil {
		slog.Warn("rclone", "kind", x.Kind, "host", x.Host, "out", string(out))
		return x.failed(string(out))
	}
	return nil
}

// Prefer the rclone bundled with YesNAS: Ubuntu's 1.60 hangs when reading SFTP.
func rclone() string {
	if own := "/usr/local/lib/yesnas/rclone"; exec.Command(own, "version").Run() == nil {
		return own
	}
	return "/usr/bin/rclone"
}

func (m *Manager) rcloneMount(ctx context.Context, x *saved, dir string) error {
	_ = os.Remove(x.keyFile())
	err := os.MkdirAll(dataDir, 0o700)
	text := ""
	if err == nil {
		text, err = x.config(ctx, x.keyFile())
	}
	if err == nil {
		err = os.WriteFile(x.conf(), []byte(text), 0o600)
	}
	if err == nil {
		err = x.try(ctx, x.conf())
	}
	if err != nil {
		return err
	}
	_ = exec.CommandContext(ctx, "systemctl", "stop", x.unit()).Run()
	args := []string{"--quiet", "--collect", "--unit=" + x.unit(), "--service-type=notify", "--property=TimeoutStartSec=25", "--property=TimeoutStopSec=30",
		rclone(), "mount", x.remote(), dir, "--config", x.conf(), "--allow-other", "--uid", strconv.Itoa(m.UID), "--gid", strconv.Itoa(m.GID),
		"--dir-perms", "0775", "--file-perms", "0664", "--vfs-cache-mode", "writes", "--cache-dir", filepath.Join(cacheDir, x.ID), "--dir-cache-time", "30s", "--contimeout", "10s", "--timeout", "30s"}
	if x.ReadOnly {
		args = append(args, "--read-only")
	}
	if out, err := exec.CommandContext(ctx, "systemd-run", args...).CombinedOutput(); err != nil {
		return errors.New("Couldn't mount: " + strings.TrimSpace(string(out)))
	}
	return nil
}

/* —— connection —— */

func (m *Manager) test(ctx context.Context, x *saved) error {
	dir, err := os.MkdirTemp("", "yesnas-net-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	if x.kernel() {
		if err := m.kernelMount(ctx, x, dir, true); err != nil {
			return err
		}
		return exec.Command("umount", "-l", dir).Run()
	}
	key := filepath.Join(dir, "key")
	defer os.Remove(key)
	text, err := x.config(ctx, key)
	if err != nil {
		return err
	}
	conf := filepath.Join(dir, "conf")
	defer os.Remove(conf)
	if err := os.WriteFile(conf, []byte(text), 0o600); err != nil {
		return err
	}
	return x.try(ctx, conf)
}

// mounted looks only at the system's mount table and does not touch the remote server.
func mounted(dir string) bool {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) > 4 && f[4] == dir {
			return true
		}
	}
	return false
}

func (m *Manager) connect(ctx context.Context, x *saved) error {
	dir := x.Mount.Mount
	if mounted(dir) {
		if m.find(x.ID) == x && x.On {
			return nil
		}
		return errors.New(dir + " already has other storage mounted")
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		list, e := os.ReadDir(dir)
		if i, e2 := os.Lstat(dir); e != nil || e2 != nil || !i.IsDir() || len(list) > 0 {
			return errors.New(dir + " already contains files. Choose another mount point.")
		}
	}
	var err error
	if x.kernel() {
		err = m.kernelMount(ctx, x, dir, x.ReadOnly)
	} else {
		err = m.rcloneMount(ctx, x, dir)
	}
	if err != nil {
		_ = os.Remove(dir) // only deletes an empty folder
	}
	return err
}

func (m *Manager) disconnect(ctx context.Context, x *saved) error {
	dir := x.Mount.Mount
	m.mu.Lock()
	ours, dead := x.On, x.Status == "error"
	m.mu.Unlock()
	if ours && mounted(dir) {
		args := []string{dir}
		if dead { // the server is gone, and a normal unmount would hang
			args = []string{"-l", dir}
		}
		c, cancel := context.WithTimeout(ctx, patience)
		defer cancel()
		if err := exec.CommandContext(c, "umount", args...).Run(); err != nil {
			return errors.New("In use. Stop the containers or programs using it first.")
		}
	}
	if !x.kernel() {
		_ = exec.CommandContext(ctx, "systemctl", "stop", x.unit()).Run()
	}
	if !mounted(dir) {
		_ = os.Remove(dir)
	}
	return nil
}

// hung is how long rclone may go without responding before it counts as stuck.
const hung = 3 * time.Minute

// reset ends a stuck rclone: a normal exit would have to wait for it, so it can only be killed. keep reconnects afterward.
func (m *Manager) reset(ctx context.Context, x *saved) {
	if x.kernel() {
		return
	}
	slog.Warn("network storage stuck", "mount", x.Mount.Mount)
	_ = exec.CommandContext(ctx, "systemctl", "kill", "--signal=KILL", x.unit()).Run()
	_ = exec.CommandContext(ctx, "systemctl", "stop", x.unit()).Run()
	if mounted(x.Mount.Mount) {
		_ = exec.CommandContext(ctx, "umount", "-l", x.Mount.Mount).Run()
	}
	m.mu.Lock()
	delete(m.tried, x.ID)
	m.mu.Unlock()
}

// probe queries capacity, and also learns whether the server is still there.
func (m *Manager) probe(x *saved) {
	m.mu.Lock()
	if !m.probing[x.ID].IsZero() {
		m.mu.Unlock()
		return
	}
	m.probing[x.ID] = time.Now()
	m.mu.Unlock()
	done := make(chan error, 1)
	var st syscall.Statfs_t
	go func() {
		err := syscall.Statfs(x.Mount.Mount, &st)
		m.mu.Lock()
		delete(m.probing, x.ID)
		m.mu.Unlock()
		done <- err
	}()
	err := errors.New("The server isn't responding")
	select {
	case err = <-done:
	case <-time.After(12 * time.Second):
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !x.On {
		return
	}
	x.Total, x.Used, x.Free = 0, 0, 0
	if err != nil {
		x.Status, x.Error = "error", "The server isn't responding"
		return
	}
	x.Status, x.Error = "on", ""
	// for servers that do not report capacity, rclone writes 1 PB
	if unit := uint64(st.Bsize); st.Blocks*unit < 1<<50 {
		x.Total, x.Used, x.Free = st.Blocks*unit, (st.Blocks-st.Bfree)*unit, st.Bavail*unit
	}
}

// Run keeps the connection: reconnects when dropped, at one-minute intervals.
func (m *Manager) Run(ctx context.Context) {
	for {
		m.mu.Lock()
		list := slices.Clone(m.list)
		m.mu.Unlock()
		for _, x := range list {
			m.keep(ctx, x)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}

func (m *Manager) keep(ctx context.Context, x *saved) {
	m.op.Lock()
	defer m.op.Unlock()
	if m.find(x.ID) != x || !x.On {
		return
	}
	dir := x.Mount.Mount
	if mounted(dir) && !x.kernel() && exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", x.unit()).Run() != nil {
		_ = exec.CommandContext(ctx, "umount", "-l", dir).Run() // rclone exited unexpectedly
	}
	m.mu.Lock()
	since := m.probing[x.ID]
	m.mu.Unlock()
	if mounted(dir) && !since.IsZero() && time.Since(since) > hung {
		m.reset(ctx, x)
	}
	if mounted(dir) {
		go m.probe(x)
		return
	}
	if time.Since(m.tried[x.ID]) < time.Minute {
		return
	}
	m.tried[x.ID] = time.Now()
	if err := m.connect(ctx, x); err != nil {
		m.set(x, true, "error", err.Error())
		return
	}
	m.set(x, true, "on", "")
}
