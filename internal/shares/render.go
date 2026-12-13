package shares

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"yesnas/internal/i18n"

	"yesnas/internal/snaps"
	"yesnas/internal/sys"
)

func uid(i fs.FileInfo) int         { return int(i.Sys().(*syscall.Stat_t).Uid) }
func atime(i fs.FileInfo) time.Time { return time.Unix(i.Sys().(*syscall.Stat_t).Atim.Unix()) }

// render writes the Samba and NFS configuration and reloads only when it changed.
func (m *Manager) render(ctx context.Context) error {
	all, err := roots(ctx)
	if err != nil {
		return err
	}
	delete(all, m.paused)
	owner, err := user.LookupId(strconv.Itoa(m.UID))
	if err != nil {
		return err
	}
	names := map[int64]string{}
	for _, u := range m.spec.Users {
		names[u.ID] = u.account()
	}
	personalDirs(m.spec, m.UID, m.GID)
	included, err := personalFiles(m.spec, names)
	if err != nil {
		return err
	}
	if err := m.samba(ctx, smbText(m.spec, all, names, owner.Username), mapText(m.spec.Users), included); err != nil {
		return err
	}
	m.decoys(all)
	links(m.spec, all)
	if err := m.nfs(ctx); err != nil {
		return err
	}
	exports := exportsText(m.spec, all, m.UID, m.GID)
	old, _ := os.ReadFile(exportsFile)
	if string(old) == exports || len(old) == 0 && exports == header {
		return nil
	}
	if err := write(exportsFile, exports, 0o644); err != nil {
		return err
	}
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", units["NFS"]).Run() != nil {
		return nil
	}
	err = sys.Run(ctx, "exportfs", "-ra")
	_ = exec.CommandContext(ctx, "exportfs", "-f").Run() // release the hold so the storage pool can be unmounted
	return err
}

// nfs writes the NFS service settings; changing the version needs a service restart to take effect.
func (m *Manager) nfs(ctx context.Context) error {
	_, err := os.Stat(nfsConf)
	if (err == nil) == m.spec.Options.NFS4 {
		return nil
	}
	if m.spec.Options.NFS4 {
		err = write(nfsConf, header+"[nfsd]\nvers3=n\n", 0o644)
	} else {
		err = os.Remove(nfsConf)
	}
	if err != nil {
		return err
	}
	return sys.Run(ctx, "systemctl", "try-restart", units["NFS"])
}

// included is whether the "My Files" include changed: its content is in other files, so it must be re-read even if the main configuration did not change.
func (m *Manager) samba(ctx context.Context, conf, names string, included bool) error {
	oldConf, _ := os.ReadFile(smbConf)
	oldMap, _ := os.ReadFile(userMap)
	main, err := os.ReadFile(mainConf)
	if err != nil {
		return nil // not installed
	}
	include := "include = " + smbConf
	added := !strings.Contains(string(main), "\n"+include)
	if string(oldConf) == conf && string(oldMap) == names && !added && !included {
		return nil
	}
	if err := write(userMap, names, 0o644); err != nil {
		return err
	}
	if err := write(smbConf, conf, 0o644); err != nil {
		return err
	}
	if added {
		if _, err := os.Stat(mainConf + ".before-yesnas"); errors.Is(err, fs.ErrNotExist) {
			if err := write(mainConf+".before-yesnas", string(main), 0o644); err != nil {
				return err
			}
		}
		if err := write(mainConf, strings.TrimRight(string(main), "\n")+"\n\n"+header+include+"\n", 0o644); err != nil {
			return err
		}
	}
	if err := sys.Run(ctx, "testparm", "-s", "--suppress-prompt", mainConf); err != nil {
		_ = write(userMap, string(oldMap), 0o644)
		_ = write(smbConf, string(oldConf), 0o644)
		if added {
			_ = write(mainConf, string(main), 0o644)
		}
		return err
	}
	if exec.CommandContext(ctx, "smbcontrol", "all", "reload-config").Run() != nil {
		return nil // Samba is not running
	}
	count(ctx)
	// disconnect people already connected right away if they lost permission
	time.Sleep(300 * time.Millisecond)
	for _, s := range m.spec.Shares {
		if out, err := exec.CommandContext(ctx, "smbcontrol", "smbd", "close-denied-share", s.Name).CombinedOutput(); err != nil {
			slog.Warn("close-denied-share", "share", s.Name, "out", string(out))
		}
	}
	return nil
}

// In smbText all files belong to owner: share permissions decide who can read and write, so no per-file permissions are needed and containers can use them directly.
func smbText(spec Spec, roots map[string]string, names map[int64]string, owner string) string {
	on := map[int64]bool{}
	for _, u := range spec.Users {
		on[u.ID] = u.On
	}
	list := func(ids []int64) string {
		var out []string
		for _, id := range ids {
			if on[id] && !slices.Contains(out, names[id]) {
				out = append(out, names[id])
			}
		}
		if len(out) == 0 {
			return "nobody" // empty means no restriction
		}
		return strings.Join(out, " ")
	}
	var b strings.Builder
	// an unknown user name is an error; do not quietly treat it as guest: a Mac would not ask for a password and would only say the share does not exist
	fmt.Fprintf(&b, "%s[global]\n   username map = %s\n   map to guest = never\n   smbd profiling level = count\n", header, userMap)
	if spec.Options.SMB3 {
		b.WriteString("   server min protocol = SMB3\n")
	}
	if spec.Options.Encrypt {
		b.WriteString("   server smb encrypt = required\n")
	}
	for _, s := range spec.Shares {
		base := roots[s.Pool]
		if !s.SMB || base == "" {
			continue
		}
		vfs, extra := "catia fruit streams_xattr", ""
		if s.Pool != System && s.Pool != Root && browsable(base) {
			vfs = "shadow_copy2 " + vfs
			extra = fmt.Sprintf("   shadow:snapdir = %s\n   shadow:basedir = %s\n   shadow:format = %%Y-%%m-%%d_%%H-%%M-%%S\n   shadow:localtime = yes\n   shadow:sort = desc\n", filepath.Join(base, snaps.Folder), base)
		}
		var veto []string
		if s.Dir == "" { // the snapshot folder cannot be renamed or deleted; "Previous Versions" is not affected
			veto = append(veto, snaps.Folder)
		}
		if v := personalVeto(spec, filepath.Join(base, s.Dir)); v != "" { // others' personal folders are reached from "My Files"
			veto = append(veto, v)
		}
		if len(veto) > 0 {
			extra += "   veto files = /" + strings.Join(veto, "/") + "/\n"
		}
		if spec.Options.Audit {
			vfs = "full_audit " + vfs
			extra += "   full_audit:prefix = %u|%I|%S\n   full_audit:success = renameat unlinkat\n   full_audit:failure = none\n   full_audit:facility = LOCAL5\n   full_audit:priority = NOTICE\n"
		}
		if s.Recycle {
			vfs = "recycle " + vfs
			extra += "   recycle:repository = " + recycleBin + "\n   recycle:keeptree = yes\n   recycle:versions = yes\n   recycle:touch = yes\n   recycle:directory_mode = 0775\n   recycle:exclude = .DS_Store, ._*, ~$*, *.tmp\n"
		}
		fmt.Fprintf(&b, `
[%s]
   path = %s
   guest ok = no
   smbd profiling share = yes
   access based share enum = yes
   valid users = %s
   read only = yes
   write list = %s
   force user = %s
   force group = %s
   create mask = 0664
   directory mask = 0775
   vfs objects = %s
   fruit:metadata = stream
%s`, s.Name, filepath.Join(base, s.Dir), list(slices.Concat(s.Read, s.Write)), list(s.Write), owner, "+"+owner, vfs, extra)
	}
	b.WriteString(personalSection(spec, names, owner))
	return b.String()
}

// browsable means the storage pool allows browsing snapshots, shown as "Previous Versions" in Windows.
var browsable = func(base string) bool {
	i, err := os.Lstat(filepath.Join(base, snaps.Folder))
	return err == nil && i.IsDir() && uid(i) == 0 && i.Mode().Perm()&0o005 == 0o005
}

// mapText lets users log in to shares with their own name (which can be Chinese).
func mapText(users []User) string {
	b := strings.Builder{}
	b.WriteString(header)
	for _, u := range users {
		if u.linked() == "" {
			fmt.Fprintf(&b, "!%s = \"%s\"\n", u.account(), u.Name)
		}
	}
	return b.String()
}

func exportsText(spec Spec, roots map[string]string, uid, gid int) string {
	var b strings.Builder
	b.WriteString(header)
	mode := "sync"
	if spec.Options.Async {
		mode = "async"
	}
	for _, s := range spec.Shares {
		base := roots[s.Pool]
		if !s.NFS || base == "" {
			continue
		}
		// subtree_check: do not let people get around to folders outside the share
		opt := fmt.Sprintf("(rw,%s,all_squash,anonuid=%d,anongid=%d,subtree_check", mode, uid, gid)
		if s.Pool != System && !strings.ContainsAny(base, " ,()") {
			opt += ",mountpoint=" + base
		}
		fmt.Fprintf(&b, "\"%s\"", filepath.Join(base, s.Dir))
		for _, h := range s.Hosts {
			b.WriteString(" " + h + opt + ")")
		}
		b.WriteString("\n")
	}
	return b.String()
}

type Old struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Manual lists the shares the user wrote in smb.conf.
func Manual(conf string) (out []Old) {
	name := ""
	for l := range strings.Lines(conf) {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
			name = l[1 : len(l)-1]
			if !slices.Contains(reserved, strings.ToLower(name)) {
				out = append(out, Old{Name: name})
			}
		} else if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(strings.ToLower(k)) == "path" && len(out) > 0 && out[len(out)-1].Name == name {
			out[len(out)-1].Path = strings.TrimSpace(v)
		}
	}
	return out
}

// Decoys are the ransomware-protection decoy files, placed at the top level of every share. One name sorts first and one last, so ransomware meets one of them first from either end.
var Decoys = i18n.DecoyNames

const decoyMark = i18n.DecoyMark // file content, also used to recognize decoys

// DecoyText is the content of the decoy files.
func DecoyText() []byte { return bytes.Repeat([]byte(decoyMark), 400) }

// decoys places decoy files when ransomware protection is on and takes them back when it is off; files not placed by us are left alone.
// Machine is the share the VM itself uses (system install images, file transfer); it gets no decoys, so they do not show up inside the VM.
func Machine(name string) bool { return strings.HasPrefix(name, "vm-") }

func (m *Manager) decoys(roots map[string]string) {
	for _, s := range m.spec.Shares {
		base := roots[s.Pool]
		if !s.SMB || base == "" {
			continue
		}
		want := m.spec.Options.Audit && !Machine(s.Name)
		for _, n := range Decoys {
			p := filepath.Join(base, s.Dir, n)
			b, err := os.ReadFile(p)
			switch {
			case want && errors.Is(err, fs.ErrNotExist):
				// do not follow links and do not overwrite existing ones
				f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o664)
				if err != nil {
					slog.Warn("decoy", "path", p, "err", err)
					continue
				}
				_, err = f.Write(DecoyText())
				err = errors.Join(err, f.Chown(m.UID, m.GID), f.Close())
				if err != nil {
					slog.Warn("decoy", "path", p, "err", err)
				}
			case !want && err == nil && bytes.HasPrefix(b, []byte(decoyMark)):
				_ = os.Remove(p)
			}
		}
	}
}

// FTPDir holds a link to each shared folder; after FTP login users start here.
const FTPDir = "/srv/yesnas-ftp"

// links makes the links in the FTP directory match the shared folders: new ones added, removed ones taken away.
func links(spec Spec, roots map[string]string) {
	if err := os.MkdirAll(FTPDir, 0o755); err != nil {
		return
	}
	want := map[string]string{}
	for _, s := range spec.Shares {
		if base := roots[s.Pool]; base != "" && !Machine(s.Name) && !strings.ContainsAny(s.Name, "/\x00") {
			want[s.Name] = filepath.Join(base, s.Dir)
		}
	}
	old, _ := os.ReadDir(FTPDir)
	for _, e := range old {
		p := filepath.Join(FTPDir, e.Name())
		if e.Type()&fs.ModeSymlink == 0 {
			continue // not placed by us, leave it alone
		}
		if t, _ := os.Readlink(p); t != want[e.Name()] {
			_ = os.Remove(p)
		}
	}
	for name, target := range want {
		p := filepath.Join(FTPDir, name)
		if _, err := os.Lstat(p); err == nil {
			continue
		}
		_ = os.Symlink(target, p)
	}
}
