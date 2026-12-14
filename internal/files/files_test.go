package files

import (
	"archive/zip"
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeShares struct{ root string }

func (f fakeShares) Places() []Place { return []Place{{Name: "Pool", Path: f.root}} }
func (f fakeShares) Shared() []Place { return []Place{{Name: "Shared", Path: f.root + "/share/pub"}} }

func TestMovable(t *testing.T) {
	s := &Service{shares: fakeShares{"/mnt/a"}, home: "/home/x", exe: "/home/x/app/bin"}
	for path, want := range map[string]bool{
		"/": false, "/mnt": false, "/mnt/a": false, "/mnt/a/share": false, "/mnt/a/share/pub": false, "/mnt/a/share/pub/f": true, "/mnt/a/share2": true,
		"/home": false, "/home/x": false, "/home/x/app": false, "/home/x/ap": true,
	} {
		if got := s.movable(path) == nil; got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
}

func TestReceiveKeepsExisting(t *testing.T) {
	dir := t.TempDir()
	for _, want := range []string{"a.txt", "a 2.txt", "a 3.txt"} {
		p, err := receive(dir, "a.txt", strings.NewReader(want))
		if err != nil || filepath.Base(p) != want {
			t.Fatal(p, err)
		}
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Fatal(string(b))
		}
	}
	for _, bad := range []string{"", "..", "a/b", trashName} {
		if _, err := receive(dir, bad, strings.NewReader("")); err == nil {
			t.Error(bad)
		}
	}
	if l, _ := os.ReadDir(dir); len(l) != 3 {
		t.Error("leftover files", l)
	}
}

func TestPackSkipsLinks(t *testing.T) {
	dir := t.TempDir()
	top := filepath.Join(dir, "top")
	os.MkdirAll(top+"/sub", 0o755)
	os.WriteFile(dir+"/secret", []byte("x"), 0o600)
	os.WriteFile(top+"/sub/f", []byte("hello"), 0o600)
	os.Symlink(dir+"/secret", top+"/link")
	var b bytes.Buffer
	if err := pack(&b, []string{top}, nil); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := ""
	for _, f := range z.File {
		names += f.Name + " "
	}
	if names != "top/ top/sub/ top/sub/f " {
		t.Error(names)
	}
}

func TestSendNeverRunsScripts(t *testing.T) {
	dir := t.TempDir()
	for name, inline := range map[string]bool{"a.html": false, "a.svg": false, "a.js": false, "a.jpg": true, "a.mp4": true, "a.pdf": true, "a": false} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("<script>"), 0o600)
		w := httptest.NewRecorder()
		send(w, httptest.NewRequest("GET", "/", nil), []string{p}, false, nil)
		if got := w.Header().Get("Content-Disposition") == ""; got != inline {
			t.Errorf("%s inline %v", name, got)
		}
	}
}
