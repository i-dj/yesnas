package admin

import (
	"encoding/json"
	"os"
	"testing"
)

func TestHosts(t *testing.T) {
	for old, want := range map[string]string{
		"127.0.0.1 localhost\n127.0.1.1 old\n\n::1 x\n": "127.0.0.1 localhost\n127.0.1.1 nas\n\n::1 x\n",
		"127.0.0.1 localhost\n":                         "127.0.0.1 localhost\n127.0.1.1 nas\n",
	} {
		if got := hosts(old, "nas"); got != want {
			t.Errorf("got %q", got)
		}
	}
}

func TestPlan(t *testing.T) {
	good := Request{Iface: "eth0", IP: "192.168.1.9", Prefix: 24, Gateway: "192.168.1.1", DNS: []string{"1.1.1.1"}}
	for name, c := range map[string]struct {
		action string
		edit   func(*Request)
		want   string // empty means it should be rejected
	}{
		"static":         {"iface", func(*Request) {}, `{"addresses":["192.168.1.9/24"],"dhcp4":false,"nameservers":{"addresses":["1.1.1.1"]},"routes":[{"to":"default","via":"192.168.1.1"}]}`},
		"dhcp":           {"iface", func(r *Request) { r.DHCP, r.DNS = true, nil }, `{"dhcp4":true}`},
		"dhcp, own dns":  {"dns", func(r *Request) { r.DHCP = true }, `{"dhcp4-overrides":{"use-dns":false},"nameservers":{"addresses":["1.1.1.1"]}}`},
		"ipv6 off":       {"ipv6", func(*Request) {}, `{"accept-ra":false,"link-local":[]}`},
		"gateway away":   {"iface", func(r *Request) { r.Gateway = "10.0.0.1" }, ""},
		"same gateway":   {"iface", func(r *Request) { r.Gateway = r.IP }, ""},
		"bad prefix":     {"iface", func(r *Request) { r.Prefix = 31 }, ""},
		"static, no dns": {"dns", func(r *Request) { r.DNS = nil }, ""},
		"bad dns":        {"dns", func(r *Request) { r.DNS = []string{"x"} }, ""},
	} {
		r := good
		c.edit(&r)
		_, set, _, err := plan(c.action, r)
		if (err != nil) != (c.want == "") {
			t.Errorf("%s: err %v", name, err)
			continue
		}
		if b, _ := json.Marshal(set); err == nil && string(b) != c.want {
			t.Errorf("%s: %s", name, b)
		}
	}
}

func TestOrigin(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(dir+"/00-a.yaml", []byte("network:\n  ethernets:\n    eth1: {}\n"), 0o600)
	a, ok1 := origin(dir, "eth1")
	if _, ok2 := origin(dir, "eth0"); a != "00-a" || !ok1 || ok2 {
		t.Error("wrong file")
	}
}
