package shares

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
)

// After SSH login a user sees only the folders given in "Data access": at login the session gets its own mount view,
// /mnt, /srv, /media and /home are replaced with empty ones, then the viewable folders (and the user's home) are mounted back in place.
// Permissions on the drives are untouched; shares, containers and VMs are unaffected. Scheduled tasks and systemd user services use the same view so they cannot bypass it.
// All files in shares belong to the program's account (owner). Writable folders are mounted back with an ID mapping: in the session they look like the user's own, while new files on the drive still belong to owner,
// so writing works without changing permissions on the drive; if the filesystem does not support it, they are mounted as usual: viewable but not writable.

// Folder is a folder that can be browsed.
type Folder struct {
	Path  string `json:"path"`
	Write bool   `json:"write"`
	Hide  bool   `json:"hide,omitempty"` // cover with an empty layer: others' personal folders
}

const (
	viewDir    = "/etc/yesnas/ssh-view"                     // folders each account can see, one per line: ro|rw path
	viewConf   = "/etc/security/namespace.d/yesnas.conf"    // which accounts get the changed view at login
	viewScript = "/etc/security/namespace.d/yesnas-view.sh" // script that changes the view, run as root in the new mount namespace
	viewPoly   = "/var/lib/yesnas-view"                     // directory used temporarily while changing the view
	viewUnit   = "/etc/systemd/system/user@%s.service.d/yesnas-view.conf"
	pamLine    = "session required pam_namespace.so mount_private ignore_config_error"
)

// These directories are empty in a restricted session; only the viewable ones are mounted back
var hidden = []string{"/mnt", "/media", "/srv", "/home", SystemRoot}

const script = /* written into the script */ `#!/bin/sh
# Managed by YesNAS. Do not edit by hand. Arguments: temp dir, instance dir, whether new, user name
poly="$1"
user="$4"
list="/etc/yesnas/ssh-view/$user"
[ -f "$list" ] || exit 1
home=$(getent passwd "$user" | cut -d: -f6)
uid=$(id -u "$user") gid=$(id -g "$user")
set -- $(sed -n 's/^owner //p' "$list")
map="u:$1:$uid:1 g:$2:$gid:1"
mkdir -p "$poly/orig" || exit 1
for d in ROOTS; do
	[ -d "$d" ] || continue
	mkdir -p "$poly/orig$d" || exit 1
	mount --rbind "$d" "$poly/orig$d" || exit 1
	mount -t tmpfs -o mode=755,size=4m,nosuid,nodev yesnas-view "$d" || exit 1
done
{ echo "rw $home"; cat "$list"; } | while read -r mode path; do
	case "$path" in PATTERN) ;; *) continue ;; esac
	if [ "$mode" = hide ]; then
		[ -d "$path" ] && mount -t tmpfs -o mode=755,size=1m,nosuid,nodev yesnas-view "$path"
		continue
	fi
	src="$poly/orig$path"
	[ -d "$src" ] || continue
	mkdir -p -- "$path" || continue
	if [ "$mode" = rw ] && [ "$path" != "$home" ] && [ -n "$1" ] && mount --rbind -o X-mount.idmap="$map" -- "$src" "$path" 2>/dev/null; then
		continue
	fi
	mount --rbind -- "$src" "$path" || continue
	[ "$mode" = rw ] || mount -o remount,bind,ro -- "$path"
done
for d in ROOTS; do
	umount -R -l "$poly/orig$d" 2>/dev/null
done
exit 0
`

// restricted returns the accounts to restrict and the folders they can see. Administrators and accounts that can use sudo are not restricted.
// When a viewable folder contains the level that holds personal folders, that level is covered and the user's own personal folder is mounted back.
func restricted(users []User, personal string) map[string][]Folder {
	out := map[string][]Folder{}
	for _, u := range users {
		if u.Admin || !u.SSH || !u.On {
			continue
		}
		name := u.account()
		if name != strings.ToLower(u.Name) || canSudo(name) {
			continue // an account without SSH enabled cannot log in anyway
		}
		out[name] = viewList(u, personal)
	}
	return out
}

// viewList is the folders mounted after an account's SSH login, sorted in mount order.
func viewList(u User, personal string) []Folder {
	var list []Folder
	for _, f := range u.Folders {
		p := filepath.Clean(f.Path)
		if filepath.IsAbs(p) && !strings.ContainsAny(p, "\n\r:\"\\") {
			list = append(list, Folder{Path: p, Write: f.Write})
		}
	}
	if personal != "" && slices.ContainsFunc(list, func(f Folder) bool { return under(personal, f.Path) }) {
		list = append(list, Folder{Path: filepath.Clean(personal), Hide: true})
	}
	if p := filepath.Clean(u.Personal); u.Personal != "" && filepath.IsAbs(p) && !strings.ContainsAny(p, "\n\r:\"\\") && !slices.ContainsFunc(list, func(f Folder) bool { return f.Path == p }) {
		list = append(list, Folder{Path: p, Write: u.PersonalWrite})
	}
	// mount upper folders first, lower ones on top of them; for equal length, the covering one goes after the mounted one
	slices.SortStableFunc(list, func(a, b Folder) int { return cmp.Compare(len(a.Path), len(b.Path)) })
	return list
}

func (f Folder) mode() string {
	if f.Hide {
		return "hide"
	}
	if f.Write {
		return "rw"
	}
	return "ro"
}

// under says p is dir or inside it.
func under(p, dir string) bool {
	p, dir = filepath.Clean(p), filepath.Clean(dir)
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// viewText is an account's folder list file: the first line is who owns the files, then one folder per line
func viewText(list []Folder, uid, gid int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "owner %d %d\n", uid, gid)
	for _, f := range list {
		fmt.Fprintf(&b, "%s %s\n", f.mode(), f.Path)
	}
	return b.String()
}

// sshView makes SSH sessions, scheduled tasks and user services of restricted accounts see only the viewable folders; uid and gid are the account that owns the files in shares.
func sshView(ctx context.Context, users []User, personal string, uid, gid int) error {
	want := restricted(users, personal)
	if _, err := os.Stat("/usr/lib/x86_64-linux-gnu/security/pam_namespace.so"); err != nil && len(want) > 0 {
		return errors.New("The system doesn't have pam_namespace, so the folders visible over SSH can't be limited")
	}
	if err := os.MkdirAll(viewDir, 0o755); err != nil {
		return err
	}
	// each account's folder list
	old, _ := os.ReadDir(viewDir)
	for _, e := range old {
		if _, ok := want[e.Name()]; !ok {
			_ = os.Remove(filepath.Join(viewDir, e.Name()))
		}
	}
	reload := false
	var names []string
	for name, list := range want {
		names = append(names, name)
		if err := write(filepath.Join(viewDir, name), viewText(list, uid, gid), 0o644); err != nil {
			return err
		}
		changed, err := userUnit(name, list)
		if err != nil {
			return err
		}
		reload = reload || changed
	}
	slices.Sort(names)
	// remove the user service settings of accounts no longer restricted
	units, _ := filepath.Glob(fmt.Sprintf(viewUnit, "*"))
	for _, f := range units {
		uid := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(filepath.Dir(f)), "user@"), ".service.d")
		if x, err := user.LookupId(uid); err != nil || want[x.Username] == nil && !slices.Contains(names, x.Username) {
			_ = os.Remove(f)
			_ = os.Remove(filepath.Dir(f))
			reload = true
		}
	}
	if reload {
		_ = exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
	}
	if len(names) == 0 {
		_ = os.Remove(viewConf)
		return pam(false)
	}
	if err := os.MkdirAll(viewPoly, 0o755); err != nil {
		return err
	}
	pat := make([]string, len(hidden))
	for i, d := range hidden {
		pat[i] = d + "/*"
	}
	sh := strings.NewReplacer("ROOTS", strings.Join(hidden, " "), "PATTERN", strings.Join(pat, "|")).Replace(script)
	if err := write(viewScript, sh, 0o755); err != nil {
		return err
	}
	conf := /* written into the config file */ "# Managed by YesNAS: after signing in these accounts see only the folders granted to them\n" + viewPoly + " " + viewPoly + "/ tmpfs:iscript=yesnas-view.sh ~" + strings.Join(names, ",") + "\n"
	if err := write(viewConf, conf, 0o644); err != nil {
		return err
	}
	return pam(true)
}

// userUnit gives an account's systemd user service the same view; returns whether anything changed.
func userUnit(name string, list []Folder) (bool, error) {
	x, err := user.Lookup(name)
	if err != nil {
		return false, err
	}
	var tmp, rw, ro []string
	for _, d := range hidden {
		tmp = append(tmp, d+":mode=755")
	}
	rw = append(rw, `"-`+x.HomeDir+`"`)
	for _, f := range list {
		if f.Hide {
			tmp = append(tmp, `"`+f.Path+`:mode=755"`)
		} else if f.Write {
			rw = append(rw, `"-`+f.Path+`"`)
		} else {
			ro = append(ro, `"-`+f.Path+`"`)
		}
	}
	want := /* written into the config file */ "# Managed by YesNAS\n[Service]\nTemporaryFileSystem=" + strings.Join(tmp, " ") + "\nBindPaths=" + strings.Join(rw, " ") + "\n"
	if len(ro) > 0 {
		want += "BindReadOnlyPaths=" + strings.Join(ro, " ") + "\n"
	}
	f := fmt.Sprintf(viewUnit, x.Uid)
	if old, _ := os.ReadFile(f); string(old) == want {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return false, err
	}
	return true, write(f, want, 0o644)
}

// pam adds or removes the line that changes the view in the SSH and scheduled task login flows.
func pam(on bool) error {
	for _, f := range []string{"/etc/pam.d/sshd", "/etc/pam.d/cron", "/etc/pam.d/atd"} {
		b, err := os.ReadFile(f)
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		var lines []string
		for l := range strings.Lines(string(b)) {
			if strings.TrimRight(l, "\n") != pamLine {
				lines = append(lines, l)
			}
		}
		s := strings.Join(lines, "")
		if on {
			if !strings.HasSuffix(s, "\n") {
				s += "\n"
			}
			s += pamLine + "\n"
		}
		if s == string(b) {
			continue
		}
		if err := write(f, s, 0o644); err != nil {
			return err
		}
		slog.Info("pam", "file", f, "on", on)
	}
	return nil
}
