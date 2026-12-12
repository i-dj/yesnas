package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pkg builds an installation package: yesnas is a script that prints the build number.
func pkg(t *testing.T, build string, skip string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	files := map[string]string{"yesnas": "#!/bin/sh\necho " + build + "\n", "yesnas-helper": "helper " + build, "README": "ignored"}
	for name, body := range files {
		if name == skip {
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: "./" + name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

type fake struct {
	priv  ed25519.PrivateKey
	srv   *httptest.Server
	file  []byte
	build int64
	sum   string // empty means computed from the file
	app   string
}

func newFake(t *testing.T) *fake {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{priv: priv, build: 42, app: App}
	f.file = pkg(t, "42", "")
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/pkg.tar.gz":
			_, _ = w.Write(f.file)
		case r.URL.Path == "/v1/yesnas/stable":
			if r.URL.Query().Get("platform") != Platform() {
				http.Error(w, "platform", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(f.signed())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	oldServer, oldKey := server, key
	server, key = f.srv.URL, pub
	t.Cleanup(func() { server, key = oldServer, oldKey })
	return f
}

func (f *fake) signed() Signed {
	sum := sha256.Sum256(f.file)
	hexSum := hex.EncodeToString(sum[:])
	if f.sum != "" {
		hexSum = f.sum
	}
	m := Manifest{App: f.app, Channel: "stable", Version: "2026.12.12", Build: f.build, Notes: "New features", Files: []File{
		{Platform: "linux-other", URL: f.srv.URL + "/nope", SHA256: strings.Repeat("0", 64)},
		{Platform: Platform(), Name: "pkg.tar.gz", URL: f.srv.URL + "/pkg.tar.gz", Size: int64(len(f.file)), SHA256: hexSum},
	}}
	text, _ := json.Marshal(m)
	return Signed{Manifest: string(text), Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(f.priv, text))}
}

// installed prepares a directory with an old program installed.
func installed(t *testing.T) string {
	dir := t.TempDir()
	for _, name := range Programs {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old "+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func read(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCheck(t *testing.T) {
	newFake(t)
	s, m, err := Check(context.Background(), "stable", "dev1")
	if err != nil || s == nil || m.Build != 42 || m.Notes != "New features" {
		t.Fatalf("check: %v %+v", err, m)
	}
	if f, ok := m.File(); !ok || f.Name != "pkg.tar.gz" {
		t.Fatalf("file: %+v", f)
	}
	s, m, err = Check(context.Background(), "beta", "")
	if err != nil || s != nil || m != nil {
		t.Fatalf("no release should be nil: %v", err)
	}
}

func TestVerifyRejects(t *testing.T) {
	f := newFake(t)
	s := f.signed()
	s.Manifest = strings.Replace(s.Manifest, "42", "43", 1)
	if _, err := s.Verify(); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	f.app = "other"
	if _, err := f.signed().Verify(); err == nil {
		t.Fatal("manifest for another app accepted")
	}
	// signed with someone else's key
	_, other, _ := ed25519.GenerateKey(nil)
	f.app, f.priv = App, other
	if _, err := f.signed().Verify(); err == nil {
		t.Fatal("foreign key accepted")
	}
}

func TestInstall(t *testing.T) {
	f := newFake(t)
	dir := installed(t)
	m, err := Install(context.Background(), f.signed(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "2026.12.12" {
		t.Fatalf("version %q", m.Version)
	}
	if got := read(t, filepath.Join(dir, "yesnas-helper")); got != "helper 42" {
		t.Fatalf("helper not replaced: %q", got)
	}
	for _, name := range Programs {
		if got := read(t, filepath.Join(dir, name+".old")); got != "old "+name {
			t.Fatalf("%s.old = %q", name, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "README")); err == nil {
		t.Fatal("extra file unpacked")
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".update-*"))
	if len(left) > 0 {
		t.Fatalf("work dir left behind: %v", left)
	}
}

// When it fails, none of the original programs may be touched.
func TestInstallRefuses(t *testing.T) {
	cases := map[string]func(f *fake){
		"wrong sha256":      func(f *fake) { f.sum = strings.Repeat("a", 64) },
		"build mismatch":    func(f *fake) { f.file = pkg(t, "41", "") },
		"missing helper":    func(f *fake) { f.file = pkg(t, "42", "yesnas-helper") },
		"not a newer build": func(f *fake) { f.build = 0 },
		"not gzip":          func(f *fake) { f.file = []byte("hello") },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			change(f)
			dir := installed(t)
			if _, err := Install(context.Background(), f.signed(), dir); err == nil {
				t.Fatal("installed")
			}
			for _, p := range Programs {
				if got := read(t, filepath.Join(dir, p)); got != "old "+p {
					t.Fatalf("%s changed to %q", p, got)
				}
			}
		})
	}
}
