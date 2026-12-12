package netfs

import (
	"strings"
	"testing"
)

func TestKey(t *testing.T) {
	const pem = "-----BEGIN OPENSSH PRIVATE KEY-----\nx\n-----END OPENSSH PRIVATE KEY-----\n"
	for k, ok := range map[string]bool{pem: true, "": false, "ssh-ed25519 AAAA x": false, "PuTTY-User-Key-File-3: x": false} {
		if (checkKey(k) == nil) != ok {
			t.Error(k)
		}
	}
	m := Mount{Kind: "sftp", Host: "a", User: "u"}
	own, other := m, m
	own.Auth = "own"
	other.Host, other.Auth = "b", "own"
	old := &saved{Mount: own, Pass: "p", Key: pem}
	x := &saved{Mount: other}
	if x.inherit(old) != nil || x.Key != pem || x.Pass != "p" {
		t.Error("should keep the private key")
	}
	x = &saved{Mount: other, Key: "new"}
	if x.inherit(old) != nil || x.Pass != "" {
		t.Error("a new private key must drop the old password")
	}
	if (&saved{Mount: m}).inherit(old) == nil { // the private key's password must not be sent as a login password
		t.Error("switching to password login must ask for the password again")
	}
	old = &saved{Mount: m, Pass: "p"}
	moved := m
	moved.Host = "b"
	if x = (&saved{Mount: moved}); x.inherit(old) == nil || x.Pass != "" {
		t.Error("password sent to another server")
	}
	if x = (&saved{Mount: m}); x.inherit(old) != nil || x.Pass != "p" {
		t.Error("should keep the password")
	}
}

func TestPublicKey(t *testing.T) {
	keyDir = t.TempDir()
	defer func() { keyDir = dataDir }()
	a, err := publicKey(t.Context())
	b, _ := publicKey(t.Context())
	if err != nil || a != b || !strings.HasPrefix(a, "ssh-ed25519 ") {
		t.Error(a, b, err)
	}
}
