package auth

import (
	"context"
	"testing"
	"time"
)

func TestTOTP(t *testing.T) {
	secret := []byte("12345678901234567890") // RFC 6238 Appendix B, taking the last 6 digits
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		now := time.Unix(at, 0)
		if got := totp(secret, at/period); got != want {
			t.Errorf("%d: %s, want %s", at, got, want)
		}
		step := matchStep(secret, want, now.Add(period*time.Second), 0)
		if step != at/period {
			t.Errorf("%d: step %d", at, step)
		}
		if matchStep(secret, want, now, step) != 0 {
			t.Error("a used code still works")
		}
		if matchStep(secret, want, now.Add(2*time.Minute), 0) != 0 {
			t.Error("an expired code still works")
		}
	}
	if matchStep(secret, "", time.Now(), 0) != 0 {
		t.Error("an empty code works")
	}
}

func TestNear(t *testing.T) {
	for ip, want := range map[string]bool{"192.168.1.2": true, "::ffff:10.0.0.1": true, "100.100.1.1": false, "::1": true, "fe80::1%eth0": true, "8.8.8.8": false, "2001:db8::1": false, "": false} {
		if near(ip) != want {
			t.Errorf("%q: %v", ip, !want)
		}
	}
	// a Tailscale address counts only when the request came through the tunnel: the same range is carrier-grade NAT
	if inside(context.Background(), "100.100.1.1") || !inside(FromTailnet(context.Background()), "100.100.1.1") {
		t.Error("tailnet trust")
	}
}

func TestBucket(t *testing.T) {
	for ip, want := range map[string]string{"203.0.113.9": "203.0.113.9", "::ffff:10.0.0.1": "10.0.0.1", "2001:db8:1:2:aaaa::1": "2001:db8:1:2::/64", "2001:db8:1:2:bbbb::9": "2001:db8:1:2::/64", "x": "x"} {
		if got := bucket(ip); got != want {
			t.Errorf("%q: %q, want %q", ip, got, want)
		}
	}
}
