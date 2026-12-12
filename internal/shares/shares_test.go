package shares

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRender(t *testing.T) {
	spec := Spec{
		Users: []User{{ID: 1, Name: "admin", On: true}, {ID: 2, Name: "Zoë", On: true}, {ID: 3, Name: "Wang"}},
		Shares: []Share{
			{Name: "Photos", Pool: "p", Dir: "Family/Photos", SMB: true, NFS: true, Hosts: []string{"10.0.0.0/24"}, Read: []int64{2, 3}, Write: []int64{1}, Recycle: true},
			{Name: "Private", Pool: "p", Dir: "x", SMB: true, Read: []int64{3}},
			{Name: "Offline", Pool: "gone", Dir: "x", SMB: true, NFS: true},
		},
	}
	if err := spec.check(); err == nil {
		t.Error("NFS without hosts accepted")
	}
	roots := map[string]string{"p": "/mnt/p"}
	smb := smbText(spec, roots, map[int64]string{1: "nas-1", 2: "nas-2", 3: "nas-3"}, "dj")
	for _, want := range []string{"[Photos]\n   path = /mnt/p/Family/Photos\n", "valid users = nas-2 nas-1\n", "write list = nas-1\n", "recycle catia", "valid users = nobody\n"} {
		if !strings.Contains(smb, want) {
			t.Errorf("missing %q in\n%s", want, smb)
		}
	}
	if strings.Contains(smb, "Offline") || strings.Contains(smb, "nas-3") {
		t.Error("unmounted share or disabled user present")
	}
	if got := exportsText(spec, roots, 1000, 1000); got != header+"\"/mnt/p/Family/Photos\" 10.0.0.0/24(rw,sync,all_squash,anonuid=1000,anongid=1000,subtree_check,mountpoint=/mnt/p)\n" {
		t.Error(got)
	}
	whole := smbText(Spec{Shares: []Share{{Name: "All", Pool: "p", SMB: true}}}, roots, nil, "dj")
	if !strings.Contains(whole, "path = /mnt/p\n") || !strings.Contains(whole, "veto files = /.snapshots/\n") || strings.Contains(smb, "veto") {
		t.Error(whole)
	}
	if strings.Contains(smb, "server ") {
		t.Error("default options change global settings")
	}
	spec.Options = Options{SMB3: true, Encrypt: true, Async: true}
	smb = smbText(spec, roots, nil, "dj")
	head, _, _ := strings.Cut(smb, "\n[Photos]")
	if !strings.Contains(head, "server min protocol = SMB3\n") || !strings.Contains(head, "server smb encrypt = required\n") {
		t.Error(head)
	}
	if got := exportsText(spec, roots, 1000, 1000); !strings.Contains(got, "(rw,async,") {
		t.Error(got)
	}
}

func TestCheck(t *testing.T) {
	for dir, ok := range map[string]bool{"a": true, "Family/Photos 1": true, "": false, ".": false, "..": false, "a/../b": false, "/etc": false, ".ssh": false, "a/%U": false, "a\nb": false} {
		if (checkDir(dir) == nil) != ok {
			t.Errorf("dir %q", dir)
		}
	}
	if checkPlace("p", "") != nil || checkPlace(System, "") == nil {
		t.Error("pool root must be allowed, system root must not")
	}
	for name, ok := range map[string]bool{"Photos": true, "a b": true, "a ": false, "global": false, "a]": false, "": false} {
		if (Spec{Shares: []Share{{Name: name, Dir: "x"}}}.check() == nil) != ok {
			t.Errorf("share %q", name)
		}
	}
	for name, ok := range map[string]bool{"Zoë": true, "a b": true, "@g": false, "a\"b": false, "a\nb": false} {
		if (Spec{Users: []User{{ID: 1, Name: name, On: true}}}.check() == nil) != ok {
			t.Errorf("user %q", name)
		}
	}
}

func TestManual(t *testing.T) {
	got := Manual("[global]\n path = /x\n[Share]\n   path = /data/share\n[printers]\n path = /y\n")
	if len(got) != 1 || got[0] != (Old{"Share", "/data/share"}) {
		t.Error(got)
	}
}

func TestSweep(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	old := time.Now().Add(-40 * 24 * time.Hour)
	file := func(p string, at time.Time) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, nil, 0o644)
		_ = os.Chtimes(p, at, at)
	}
	file(dir+"/a/old", old)
	file(dir+"/a/new", time.Now())
	file(out+"/keep", old)
	_ = os.Symlink(out, dir+"/link")
	sweep(dir, time.Now().Add(-recycleFor))
	for p, want := range map[string]bool{dir + "/a/old": false, dir + "/a/new": true, out + "/keep": true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Error(p)
		}
	}
}
