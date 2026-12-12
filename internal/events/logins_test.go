package events

import (
	"slices"
	"testing"
)

func TestLogins(t *testing.T) {
	var got []string
	l := newLogins(func(_ Level, _, msg string) { got = append(got, msg) })
	for _, s := range []string{
		"Accepted publickey for dj from 10.0.0.2 port 1 ssh2: ED25519 SHA256:x",
		"Accepted publickey for dj from 10.0.0.2 port 2 ssh2: ED25519 SHA256:x",
		"Disconnected from user dj 10.0.0.2 port 1",
		"Failed password for dj from 10.0.0.3 port 5 ssh2",
		"Failed password for dj from 10.0.0.3 port 5 ssh2",
		"Connection closed by authenticating user dj 10.0.0.3 port 5 [preauth]",
		"Connection closed by authenticating user root 10.0.0.3 port 6 [preauth]",
		"Failed password for invalid user a from 1.1.1.1 port 9 from 10.0.0.4 port 7 ssh2",
		"Connection closed by 10.0.0.5 port 8",
	} {
		l.line(s)
	}
	l.flush("10.0.0.3")
	l.flush("10.0.0.4")
	want := []string{
		"dj signed in to SSH from 10.0.0.2",
		"SSH sign-in failed from 10.0.0.3, username dj",
		"SSH sign-in failed from 10.0.0.4, username a from 1.1.1.1 port 9",
		"SSH sign-in failed from 10.0.0.3, 2 more times in 10 minutes",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}
