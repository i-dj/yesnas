package auth

import (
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
	for ip, want := range map[string]bool{"192.168.1.2": true, "::ffff:10.0.0.1": true, "100.100.1.1": true, "::1": true, "fe80::1%eth0": true, "8.8.8.8": false, "2001:db8::1": false, "": false} {
		if near(ip) != want {
			t.Errorf("%q: %v", ip, !want)
		}
	}
}
