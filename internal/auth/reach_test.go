package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
)

// WebDAV: an account not allowed from the internet can't come in from the internet, even with the right password; when coming in through the local proxy, it uses the address the proxy forwards
func TestReach(t *testing.T) {
	s := &Service{}
	yes, no := true, false
	out := user{id: 1, perm: Own{Remote: &yes}}
	in := user{id: 2, perm: Own{Remote: &no}}
	for _, c := range []struct {
		u    user
		ip   string
		fail bool
	}{
		{out, "8.8.8.8", false},
		{in, "8.8.8.8", true},
		{in, "192.168.1.5", false},
		{in, "100.100.1.1", true}, // carrier-grade NAT, or Tailscale outside the tunnel
		{in, "127.0.0.1", false},
	} {
		_, err := s.reach(context.Background(), c.u, c.ip)
		if errors.Is(err, ErrRemote) != c.fail {
			t.Errorf("%d %s: %v", c.u.id, c.ip, err)
		}
	}
	r := httptest.NewRequest("GET", "/dav/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", "192.168.1.2, 8.8.8.8") // the client wrote the first entry; the proxy appended the real one
	if Visitor(r) != "8.8.8.8" {
		t.Error("proxy:", Visitor(r))
	}
	r.RemoteAddr = "172.17.0.5:5000" // a proxy in a container
	if Visitor(r) != "8.8.8.8" {
		t.Error("container proxy:", Visitor(r))
	}
	if _, err := s.reach(FromTailnet(context.Background()), in, "100.100.1.1"); err != nil {
		t.Error("tunnel:", err)
	}
	r.RemoteAddr = "203.0.113.9:5000" // don't trust this header unless it comes from the local proxy
	if Visitor(r) != "203.0.113.9" {
		t.Error("forged:", Visitor(r))
	}
}
