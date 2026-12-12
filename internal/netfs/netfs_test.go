package netfs

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	ok := Mount{Name: "Office", Kind: "smb", Host: "192.168.1.2", Path: `\Café\a`, Mount: "/mnt/office"}
	x := &saved{Mount: ok}
	if err := x.check(true); err != nil || x.Path != "Café/a" {
		t.Fatal(err, x.Path)
	}
	for why, change := range map[string]func(*saved){
		"newline":     func(x *saved) { x.Pass = "a\nprovider = x" },
		"mount point": func(x *saved) { x.Mount.Mount = "/mnt/../etc" },
		"option":      func(x *saved) { x.Host = "-o" },
		"parent":      func(x *saved) { x.Path = "a/../b" },
		"no share":    func(x *saved) { x.Path = "/" },
		"comma":       func(x *saved) { x.User = "a,uid=0" },
		"no scheme":   func(x *saved) { x.Kind = "webdav" },
		"kind":        func(x *saved) { x.Kind = "local" },
	} {
		x := &saved{Mount: ok}
		change(x)
		if x.check(true) == nil {
			t.Error("accepted", why)
		}
	}
}

func TestConfig(t *testing.T) {
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip()
	}
	s, err := (&saved{Mount: Mount{Kind: "sftp", Host: "h", Port: 2222, User: "u"}, Pass: "secret"}).config(t.Context(), "")
	if err != nil || strings.Contains(s, "secret") || !strings.Contains(s, "port = 2222") || !strings.Contains(s, "pass = ") {
		t.Error(s, err)
	}
}

func TestReason(t *testing.T) {
	for out, want := range map[string]string{"mount error(13): Permission denied\nRefer to the mount.cifs(8) manual": "password", "mount error(2): No such file or directory": "folder", "dial tcp: lookup x: no such host": "not found", "odd": "odd"} {
		if got := reason(out).Error(); !strings.Contains(got, want) {
			t.Error(out, got)
		}
	}
}
