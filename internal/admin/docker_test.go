package admin

import (
	"strings"
	"testing"
)

func TestDaemonMerge(t *testing.T) {
	old := []byte(`{"registry-mirrors":["https://a.example/"],"log-opts":{"max-file":"3"},"dns":["1.1.1.1"]}`)
	d, err := ReadDaemon(old)
	if err != nil || d.Mirrors[0] != "https://a.example" || d.LogDriver != "json-file" {
		t.Fatal(d, err)
	}
	d.LiveRestore, d.Mirrors = true, nil
	out, restart, err := d.merge(old)
	if err != nil || restart || !strings.Contains(string(out), `"registry-mirrors": []`) || !strings.Contains(string(out), "1.1.1.1") || !strings.Contains(string(out), "max-file") {
		t.Fatal(string(out), restart, err)
	}
	off := d
	off.LiveRestore = false
	if out, _, _ := off.merge(out); !strings.Contains(string(out), `"live-restore": false`) {
		t.Error(string(out))
	}
	d.Subnet, d.LogMax, d.IPv6 = "172.20.0.0/16", "50m", true
	out, restart, err = d.merge(old)
	if err != nil || !restart {
		t.Fatal(restart, err)
	}
	for _, want := range []string{`"172.20.0.1/16"`, `"max-size": "50m"`, `"max-file": "3"`, ipv6Range} {
		if !strings.Contains(string(out), want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
	if back, _ := ReadDaemon(out); back.Subnet != d.Subnet || !back.IPv6 {
		t.Error(back)
	}
	for _, bad := range []Daemon{{LogDriver: "x"}, {LogDriver: "json-file", Subnet: "8.8.8.0/24"}, {LogDriver: "json-file", Mirrors: []string{"ftp://x"}}} {
		if bad.check() == nil {
			t.Error("accepted", bad)
		}
	}
}
