package security

import (
	"strings"
	"testing"

	"yesnas/internal/events"
	"yesnas/internal/i18n"
)

func TestDiff(t *testing.T) {
	first := &Snapshot{
		Files:    map[string]string{"/etc/sudoers": "a", "/etc/cron.d/x": "b"},
		Accounts: []Account{{Name: "root", UID: 0, Login: true, Admin: true}, {Name: "dj", UID: 1000, Login: true, Admin: true}, {Name: "bob", UID: 1001, Login: true}},
		Ports:    []Port{{Proto: "tcp", Addr: "0.0.0.0", Port: 22, Proc: "sshd"}, {Proto: "tcp", Addr: "0.0.0.0", Port: 41493, Proc: "rpc.mountd"}},
	}
	b := newBase(first)
	if got := diff(b, first, nil); len(got) != 0 {
		t.Fatalf("no change: %+v", got)
	}
	now := &Snapshot{
		Files: map[string]string{"/etc/sudoers": "changed", "/etc/ld.so.preload": "p"},
		Accounts: []Account{{Name: "root", UID: 0, Login: true, Admin: true}, {Name: "dj", UID: 1000, Login: true, Admin: true},
			{Name: "bob", UID: 1001, Login: true, Admin: true}, {Name: "evil", UID: 1002, Login: true}, {Name: "toor", UID: 0, Login: true}},
		Ports: []Port{{Proto: "tcp", Addr: "0.0.0.0", Port: 22, Proc: "sshd"}, {Proto: "tcp", Addr: "0.0.0.0", Port: 51111, Proc: "rpc.mountd"},
			{Proto: "tcp", Addr: "0.0.0.0", Port: 4444, Proc: "nc"}, {Proto: "tcp", Addr: "0.0.0.0", Port: 8123, Proc: "docker-proxy"}},
		Procs: []Proc{{PID: 9, Name: "x", Exe: "/tmp/x", Why: "temporary folder"}},
	}
	titles := func(list []Alert) string {
		var s []string
		for _, a := range list {
			s = append(s, strings.TrimSpace(a.Level+" "+a.Title+" "+a.Subject))
		}
		return strings.Join(s, "\n")
	}
	// do not report a new port the first time it is seen
	got := titles(diff(b, now, nil))
	for _, want := range []string{"warn Admin privilege settings changed", "bad Preloaded libraries added", "warn Scheduled tasks deleted", "warn bob became an admin", "warn New login account detected evil", "bad toor has the same privileges as root", "bad Suspicious program running: x"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "Port") {
		t.Errorf("port reported too early:\n%s", got)
	}
	// reported only if seen twice in a row; a random port changing its number is not new, container ports are ignored
	got = titles(diff(b, now, map[string]bool{"nc:4444": true, "rpc.mountd:*": true, "docker-proxy:8123": true}))
	if !strings.Contains(got, "Port 4444 opened") || strings.Contains(got, "51111") || strings.Contains(got, "8123") {
		t.Errorf("ports:\n%s", got)
	}
}

func TestPlace(t *testing.T) {
	if place("8.8.4.4") != place("8.8.200.1") || place("8.8.4.4") == place("8.9.4.4") {
		t.Fatal("ipv4")
	}
	if place("2001:db8:1:2::5") != place("2001:db8:1:ffff::1") {
		t.Fatal("ipv6")
	}
}

// Alerts are written in English and shown in Chinese on a Chinese page, names and numbers included.
func TestAlertsInChinese(t *testing.T) {
	for en, zh := range map[string]string{
		"nas-1 became an admin":          "nas-1 成了管理员",
		"Port 18190 opened":              "新开了端口 18190",
		"Suspicious program running: st": "可疑程序在运行：st",
	} {
		if got := events.Text(i18n.Zh, en); got != zh {
			t.Errorf("%q → %q, want %q", en, got, zh)
		}
	}
}
