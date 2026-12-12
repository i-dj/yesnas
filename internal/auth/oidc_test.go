package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
)

func TestSign(t *testing.T) {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	tok, err := sign(k, map[string]any{"sub": "1"})
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tok, ".")
	sig, _ := b64.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&k.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatal(err)
	}
	var head map[string]string
	b, _ := b64.DecodeString(parts[0])
	_ = json.Unmarshal(b, &head)
	if head["alg"] != "RS256" || head["kid"] != kid(&k.PublicKey) {
		t.Fatalf("head = %v", head)
	}
}

func TestPKCE(t *testing.T) {
	sum := sha256.Sum256([]byte("verifier-123"))
	g := grant{challenge: b64.EncodeToString(sum[:]), method: "S256"}
	if !pkce(g, "verifier-123") || pkce(g, "other") || pkce(g, "") {
		t.Fatal("S256")
	}
	if !pkce(grant{challenge: "abc", method: "plain"}, "abc") {
		t.Fatal("plain")
	}
}

func TestClientForm(t *testing.T) {
	f := clientForm{Name: " Photos ", Redirects: []string{"https://photos.home/auth/login", "", "app.immich:///oauth-callback", "https://photos.home/auth/login"}}
	if err := f.check(); err != nil || f.Name != "Photos" || len(f.Redirects) != 2 {
		t.Fatalf("%v %+v", err, f)
	}
	if (&clientForm{Name: "x", Redirects: []string{"not a url"}}).check() == nil {
		t.Fatal("bad url accepted")
	}
}
