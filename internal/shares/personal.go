package shares

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"yesnas/internal/i18n"
)

// The personal folder ("My Files") is a share named "My Files" in SMB: each person who connects sees their own folder.
// The share has an include with one small file per person; Samba reads it at connection time by account name (%U), and it holds that person's path.
// In a storage pool's shares, the level that holds personal folders is hidden so nobody sees others'.
const (
	personalShare = i18n.SharePersonal           // keeps the name older versions used, so mapped drives still work
	personalConf  = "/etc/samba/yesnas-personal" // one per account: path = …
	emptyDir      = "/var/lib/yesnas-empty"      // without an include the share points here and shows nothing
)

// personalUsers are the users who have a personal folder and an enabled account.
func personalUsers(spec Spec) []User {
	var out []User
	for _, u := range spec.Users {
		p := filepath.Clean(u.Personal)
		if u.On && u.Personal != "" && filepath.IsAbs(p) && !strings.ContainsAny(p, "\n\r\"") && spec.Personal != "" && under(p, spec.Personal) {
			out = append(out, u)
		}
	}
	return out
}

// personalDirs creates the level that holds personal folders and each person's folder, all owned by owner; the web side can create inside too.
func personalDirs(spec Spec, uid, gid int) {
	if spec.Personal == "" || !filepath.IsAbs(spec.Personal) {
		return
	}
	mk := func(dir string) {
		if _, err := os.Stat(dir); err == nil {
			return
		}
		if os.Mkdir(dir, 0o775) == nil {
			_ = os.Chown(dir, uid, gid)
		}
	}
	// the parent must already exist: not created when the storage pool is not mounted, so nothing is created on the system drive
	if _, err := os.Stat(filepath.Dir(spec.Personal)); err != nil {
		return
	}
	mk(spec.Personal)
	for _, u := range personalUsers(spec) {
		mk(filepath.Clean(u.Personal))
	}
}

// personalFiles writes each account's include; returns whether anything changed.
func personalFiles(spec Spec, names map[int64]string) (bool, error) {
	if err := os.MkdirAll(personalConf, 0o755); err != nil {
		return false, err
	}
	if err := os.MkdirAll(emptyDir, 0o555); err != nil {
		return false, err
	}
	want := map[string]string{".conf": ""} // %U is empty during the testparm check
	for _, u := range personalUsers(spec) {
		ro := "yes"
		if u.PersonalWrite {
			ro = "no"
		}
		want[names[u.ID]+".conf"] = fmt.Sprintf("   path = %s\n   read only = %s\n", filepath.Clean(u.Personal), ro)
	}
	changed := false
	old, _ := os.ReadDir(personalConf)
	for _, e := range old {
		if _, ok := want[e.Name()]; !ok {
			_ = os.Remove(filepath.Join(personalConf, e.Name()))
			changed = true
		}
	}
	for name, text := range want {
		f := filepath.Join(personalConf, name)
		if b, err := os.ReadFile(f); err == nil && string(b) == text {
			continue
		}
		if err := write(f, text, 0o644); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

// personalSection is the "My Files" share.
func personalSection(spec Spec, names map[int64]string, owner string) string {
	var who []string
	for _, u := range personalUsers(spec) {
		if n := names[u.ID]; n != "" && !slices.Contains(who, n) {
			who = append(who, n)
		}
	}
	if len(who) == 0 || slices.ContainsFunc(spec.Shares, func(s Share) bool { return s.Name == personalShare }) {
		return ""
	}
	return fmt.Sprintf(`
[%s]
   path = %s
   guest ok = no
   access based share enum = yes
   valid users = %s
   read only = yes
   force user = %s
   force group = +%s
   create mask = 0664
   directory mask = 0775
   vfs objects = catia fruit streams_xattr
   fruit:metadata = stream
   include = %s/%%U.conf
`, personalShare, emptyDir, strings.Join(who, " "), owner, owner, personalConf)
}

// personalVeto is the name of the level to hide in a share; empty when the share does not contain the level that holds personal folders.
// Also empty when the share is that level itself or inside someone's folder: the administrator shared it on purpose.
func personalVeto(spec Spec, path string) string {
	if spec.Personal == "" || !under(spec.Personal, path) || filepath.Clean(path) == filepath.Clean(spec.Personal) {
		return ""
	}
	return filepath.Base(spec.Personal)
}
