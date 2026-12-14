package auth

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParty(t *testing.T) {
	cases := []struct {
		host string
		tls  bool
		rp   string
	}{
		{"home.example.com:9443", true, "home.example.com"},
		{"HOME.example.com.", true, "home.example.com"},
		{"localhost:5173", false, "localhost"},
		{"home.example.com", false, ""}, // a domain needs HTTPS
		{"192.168.1.5:9443", true, ""},  // never on an IP
		{"[fd00::1]:9443", true, ""},
		{"nas:9443", true, ""}, // a bare name is no domain
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/", nil)
		r.Host = c.host
		if c.tls {
			r.TLS = &tls.ConnectionState{}
		} else {
			r.TLS = nil
		}
		_, rp, err := party(r)
		if rp != c.rp || (c.rp == "") != (err != nil) {
			t.Errorf("%s tls=%v: got %q %v, want %q", c.host, c.tls, rp, err, c.rp)
		}
	}
}

func TestCeremonyOnce(t *testing.T) {
	var c ceremonies
	k, ok := c.put(pending{user: 7, until: time.Now().Add(time.Minute)})
	if !ok {
		t.Fatal("put failed")
	}
	if p, ok := c.take(k); !ok || p.user != 7 {
		t.Fatal("first take should succeed")
	}
	if _, ok := c.take(k); ok {
		t.Fatal("a ceremony can be finished only once")
	}
	k, _ = c.put(pending{until: time.Now().Add(-time.Second)})
	if _, ok := c.take(k); ok {
		t.Fatal("an expired ceremony must be refused")
	}
}

func TestHandleRoundTrip(t *testing.T) {
	if got := handle(42); len(got) != 8 || got[7] != 42 {
		t.Fatalf("handle = %v", got)
	}
}

func TestStoreOf(t *testing.T) {
	google := []byte{0xea, 0x9b, 0x8d, 0x66, 0x4d, 0x01, 0x1d, 0x21, 0x3c, 0xe4, 0xb6, 0xb4, 0x8c, 0xb5, 0x75, 0xd4}
	zero := make([]byte, 16)
	other := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	cases := []struct {
		id     []byte
		device string
		want   string
	}{
		{google, "Android", "Google Password Manager"},
		{zero, "Mac", "iCloud Keychain"},
		{zero, "Windows", ""},
		{other, "Mac", ""}, // a security key plugged into a Mac is not iCloud Keychain
		{nil, "iPhone", "iCloud Keychain"},
	}
	for _, c := range cases {
		if got := storeOf(c.id, c.device); got != c.want {
			t.Errorf("storeOf(%x, %s) = %q, want %q", c.id, c.device, got, c.want)
		}
	}
}
