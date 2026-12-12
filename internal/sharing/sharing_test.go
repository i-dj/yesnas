package sharing

import (
	"slices"
	"testing"

	"yesnas/internal/auth"
)

func TestSpec(t *testing.T) {
	users := []auth.User{{ID: 1, Role: auth.Admin, On: true}, {ID: 2, Role: auth.Member, On: true}, {ID: 3, Role: auth.Member, On: true}}
	d := doc{
		Groups: []Group{{ID: "g", Members: []int64{2, 9}}},
		Shares: []Share{
			{ID: "a", Proto: []string{"SMB"}, ACL: []Ace{{"group", everyone, "ro"}, {"group", "g", "rw"}, {"user", "9", "rw"}, {"group", "gone", "rw"}}},
			{ID: "b", ACL: []Ace{{"user", "3", "ro"}}},
		},
	}
	d.tidy(users)
	if len(d.Groups[0].Members) != 1 || len(d.Shares[0].ACL) != 2 {
		t.Errorf("not tidy: %+v", d)
	}
	s := d.spec(users).Shares
	if !slices.Equal(s[0].Write, []int64{1, 2}) || !slices.Equal(s[0].Read, []int64{3}) || !slices.Equal(s[1].Write, []int64{1}) || !slices.Equal(s[1].Read, []int64{3}) {
		t.Errorf("%+v", s)
	}
}

// Web versus SSH: under every "Files" level and folder setting, SSH can do no more than the web page, and what it can see must be the same.
// Web rules: viewing needs at least "Files" view, changing needs edit, deleting needs full control (auth.need), and writing also needs the folder to be modifiable (auth.CanPath).
func TestSSHMatchesWeb(t *testing.T) {
	data := []auth.Folder{{Path: "/mnt/pool1/rw", Write: true}, {Path: "/mnt/pool1/ro"}}
	for _, level := range []int{auth.None, auth.View, auth.Edit, auth.Full} {
		p := auth.Perm{Apps: map[string]int{"files": level}, SSH: true, Data: data}.Clean()
		level := p.Apps["files"]
		ssh := map[string]bool{} // path → SSH writable; those not in it are invisible
		for _, f := range sshFolders(p) {
			ssh[f.Path] = f.Write
		}
		for _, f := range data {
			web := func(need int, write bool) bool { return level >= need && p.CanPath(f.Path+"/x", write) == nil }
			canRead, canWrite, canDelete := web(auth.View, false), web(auth.Edit, true), web(auth.Full, true)
			w, seen := ssh[f.Path]
			if seen != canRead {
				t.Errorf("files=%d %s: web read %v, ssh sees %v", level, f.Path, canRead, seen)
			}
			// SSH writable can change and delete, the web page must be able to do both
			if w && !(canWrite && canDelete) {
				t.Errorf("files=%d %s: ssh writable but web write=%v delete=%v", level, f.Path, canWrite, canDelete)
			}
		}
	}
}

// Files have only read-only and read-write: on save the former "modify" becomes read-write, and what the web page can write SSH can write too.
func TestFilesTwoLevels(t *testing.T) {
	p := auth.Perm{Apps: map[string]int{"files": auth.Edit}, Data: []auth.Folder{{Path: "/mnt/pool1/rw", Write: true}}}.Clean()
	if p.Apps["files"] != auth.Full {
		t.Fatalf("files edit became %d", p.Apps["files"])
	}
	if f := sshFolders(p); len(f) != 1 || !f[0].Write {
		t.Fatalf("ssh %+v", f)
	}
}
