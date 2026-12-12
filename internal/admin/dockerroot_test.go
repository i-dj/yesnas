package admin

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWithContainerdRoot(t *testing.T) {
	conf := "#   Copyright\n\n#root = \"/var/lib/containerd\"\n#state = \"/run/containerd\"\n\n[grpc]\n  root = \"x\"\n"
	out := string(withContainerdRoot([]byte(conf), "/mnt/p/docker/.engine/containerd"))
	if !strings.Contains(out, "\nroot = \"/mnt/p/docker/.engine/containerd\"\n") || !strings.Contains(out, "[grpc]\n  root = \"x\"") {
		t.Fatal(out)
	}
	back := string(withContainerdRoot([]byte(out), ""))
	if back != conf {
		t.Fatalf("back:\n%s", back)
	}
	// with no root line, put it after version
	got := string(withContainerdRoot([]byte("version = 2\n[plugins]\n"), "/a/b"))
	if got != "version = 2\nroot = \"/a/b\"\n[plugins]\n" {
		t.Fatal(got)
	}
}

func TestWithDataRoot(t *testing.T) {
	b, err := withDataRoot([]byte(`{"live-restore":true}`), "/a/docker")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["data-root"] != "/a/docker" || m["live-restore"] != true {
		t.Fatal(string(b))
	}
	b, _ = withDataRoot(b, "")
	if strings.Contains(string(b), "data-root") {
		t.Fatal(string(b))
	}
}

func TestCheckEngine(t *testing.T) {
	for _, bad := range []string{"rel/x", "/tmp/a b", "/tmp/a\"b", "/", "/tmp/x/../y", "/nope/x"} {
		if checkEngine(bad) == nil {
			t.Error("accepted", bad)
		}
	}
	if err := checkEngine("/tmp/Café"); err != nil {
		t.Error(err)
	}
}

func TestEngineUnit(t *testing.T) {
	u := string(engineUnit("/mnt/Café-1/docker/.engine"))
	if !strings.Contains(u, "RequiresMountsFor=/mnt/Café-1/docker/.engine\n") || !strings.Contains(u, "ExecStartPre=/usr/bin/test -e /mnt/Café-1/docker/.engine/.yesnas-engine\n") {
		t.Fatal(u)
	}
}
