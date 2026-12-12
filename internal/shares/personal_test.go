package shares

import (
	"strings"
	"testing"

	"yesnas/internal/i18n"
)

func TestPersonalSMB(t *testing.T) {
	old := browsable
	browsable = func(string) bool { return false }
	defer func() { browsable = old }()
	const base = "/data/" + i18n.DiskPersonal
	spec := Spec{
		Personal: base,
		Users: []User{
			{ID: 1, Name: "admin", On: true, Admin: true, Personal: base + "/admin", PersonalWrite: true},
			{ID: 2, Name: "wanger", On: true, Personal: base + "/wanger"},
			{ID: 3, Name: "off", On: false, Personal: base + "/off"},
		},
		Shares: []Share{
			{Name: "Data", Pool: System, Dir: "", SMB: true, Read: []int64{2}, Write: []int64{1}},
			{Name: "Shared", Pool: System, Dir: "share", SMB: true, Read: []int64{2}},
			{Name: "Personal", Pool: System, Dir: i18n.DiskPersonal, SMB: true, Write: []int64{1}},
		},
	}
	names := map[int64]string{1: "admin", 2: "wanger", 3: "off"}
	text := smbText(spec, map[string]string{System: "/data"}, names, "dj")
	sec := func(name string) string {
		i := strings.Index(text, "\n["+name+"]")
		if i < 0 {
			t.Fatalf("no [%s]:\n%s", name, text)
		}
		rest := text[i+1:]
		if j := strings.Index(rest[1:], "\n["); j >= 0 {
			rest = rest[:j+1]
		}
		return rest
	}
	if s := sec("Data"); !strings.Contains(s, "veto files = /.snapshots/"+i18n.DiskPersonal+"/") && !strings.Contains(s, "/"+i18n.DiskPersonal+"/") {
		t.Errorf("a share of the whole system drive should hide the personal folders:\n%s", s)
	}
	if strings.Contains(sec("Shared"), "veto") {
		t.Errorf("a share without the personal level needs no hiding")
	}
	if strings.Contains(sec("Personal"), i18n.DiskPersonal+"/") {
		t.Errorf("not hidden when an admin deliberately shares the personal level")
	}
	m := sec(personalShare)
	if !strings.Contains(m, "valid users = admin wanger\n") || !strings.Contains(m, "include = /etc/samba/yesnas-personal/%U.conf") {
		t.Errorf("personal share:\n%s", m)
	}

	got := viewList(User{ID: 2, Name: "wanger", On: true, SSH: true, Personal: base + "/wanger", Folders: []Folder{{Path: "/data"}}}, base)
	want := []Folder{{Path: "/data"}, {Path: base, Hide: true}, {Path: base + "/wanger"}}
	if len(got) != len(want) {
		t.Fatalf("SSH view %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SSH view %v", got)
		}
	}
}
