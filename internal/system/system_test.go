package system

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseLink(t *testing.T) {
	f, dns, auto := parseLink(`{"Name":"eth0","CarrierState":"carrier","DNS":[{"Address":[1,1,1,1],"ConfigSource":"static"}],
		"Addresses":[{"Family":10,"Address":[254,128,0,0,0,0,0,0,0,0,0,0,0,0,0,1],"PrefixLength":64,"ConfigSource":"foreign"},
		{"Family":2,"Address":[192,168,1,9],"PrefixLength":24,"ConfigSource":"static"}],
		"Routes":[{"Family":2,"DestinationPrefixLength":24},{"Family":2,"DestinationPrefixLength":0,"Gateway":[192,168,1,1]}]}`)
	want := Iface{ID: "eth0", Link: true, IP: "192.168.1.9", Prefix: 24, Gateway: "192.168.1.1", IPv6: true}
	if f != want || auto || len(dns) != 1 || dns[0] != "1.1.1.1" {
		t.Errorf("%+v %v %v", f, dns, auto)
	}
}

func TestParseUpgrade(t *testing.T) {
	got := parseUpgrade("Reading...\nInst bash [5.2-1] (5.2-2 Ubuntu:26.04/resolute-security [amd64]) []\nInst linux-image-9 (9.1 Ubuntu:26.04/resolute-updates [amd64])\nConf bash (5.2-2)\n")
	if len(got) != 2 || got[0] != (Package{"bash", "5.2-1", "5.2-2", true}) || got[1] != (Package{"linux-image-9", "", "9.1", false}) {
		t.Errorf("%+v", got)
	}
}

func TestCert(t *testing.T) {
	c, err := newCert()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key)); err != nil {
		t.Fatal(err)
	}
}

func TestForce(t *testing.T) {
	w := &Web{cfg: webConfig{Force: true}, ports: [2]int{8088, 8443}}
	h := w.Force(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for from, want := range map[string]string{"192.168.1.9:1234": "https://192.168.1.2:8443/a?b=1", "127.0.0.1:1234": ""} {
		r := httptest.NewRequest("GET", "http://192.168.1.2:8088/a?b=1", nil)
		r.RemoteAddr = from
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if got := rec.Header().Get("Location"); got != want {
			t.Errorf("%s: %q", from, got)
		}
	}
}
