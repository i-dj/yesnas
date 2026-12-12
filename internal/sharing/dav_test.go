package sharing

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"yesnas/internal/auth"
)

func TestDAVAccess(t *testing.T) {
	users := []auth.User{{ID: 1, Role: auth.Admin, On: true}, {ID: 2, Role: auth.Member, On: true}, {ID: 3, Role: auth.Member, On: true}}
	d := doc{Shares: []Share{
		{Name: "a", Dir: "a", Proto: []string{"SMB", webDAV}, ACL: []Ace{{"user", "2", "ro"}}},
		{Name: "b", Dir: "b", Proto: []string{"SMB"}, ACL: []Ace{{"group", everyone, "rw"}}},
		{Name: "c", Proto: []string{webDAV}, ACL: []Ace{{"user", "2", "rw"}}},
	}}
	for id, want := range map[int64]string{1: "a+c+", 2: "a-c+", 3: ""} {
		got := ""
		for _, x := range d.dav(users, id, func(Share) string { return "/x" }) {
			got += x.name + map[bool]string{true: "+", false: "-"}[x.write]
		}
		if got != want {
			t.Errorf("%d: got %s, want %s", id, got, want)
		}
	}
}

func TestDAV(t *testing.T) {
	base := t.TempDir()
	at := func(p ...string) string { return filepath.Join(append([]string{base}, p...)...) }
	write := func(p, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(at("secret"), "secret")
	write(at("rw", "old", "a.txt"), "aaa")
	write(at("rw", "page.html"), "<script>1</script>")
	write(at("ro", "r.txt"), "read")
	write(at("ro", ".snapshots", "s"), "snap")
	_ = os.Symlink(at("secret"), at("rw", "out"))
	_ = os.Symlink("../secret", at("rw", "out2"))
	long := time.Now().Add(-90 * 24 * time.Hour)
	_ = os.Chtimes(at("rw", "old", "a.txt"), long, long)
	fsys := tree{{name: "Café", path: at("rw"), write: true, recycle: true}, {name: "Read-only", path: at("ro"), whole: true}}
	locks := webdav.NewMemLS()
	do := func(method, url, body string, head ...string) (int, string) {
		r := httptest.NewRequest(method, "http://nas"+url, strings.NewReader(body))
		for i := 0; i < len(head); i += 2 {
			r.Header.Set(head[i], head[i+1])
		}
		w := httptest.NewRecorder()
		fsys.serve(w, r, locks)
		// the folder page is written by us: no sandbox but no scripts; files in shares are sandboxed
		if csp := w.Header().Get("Content-Security-Policy"); w.Code < 400 && !strings.Contains(csp, "sandbox") && (strings.Contains(csp, "script") || !strings.HasSuffix(url, "/") || !strings.Contains(csp, "default-src 'none'")) {
			t.Error("no sandbox", method, url)
		}
		return w.Code, w.Body.String()
	}
	const rw, ro = "/dav/Caf%C3%A9", "/dav/Read-only"
	for _, c := range []struct {
		method, url, body string
		want              int
		head              []string
	}{
		{"PUT", rw + "/new.txt", "hello", 201, nil},
		{"GET", rw + "/new.txt", "", 200, nil},
		{"MKCOL", rw + "/dir", "", 201, nil},
		{"MOVE", rw + "/new.txt", "", 201, []string{"Destination", "http://nas" + rw + "/dir/moved.txt"}},
		{"COPY", ro + "/r.txt", "", 201, []string{"Destination", "http://nas" + rw + "/copied.txt"}},
		{"GET", rw + "/out", "", 404, nil},
		{"GET", rw + "/out2", "", 404, nil},
		{"GET", rw + "/../../secret", "", 404, nil},
		{"GET", ro + "/r.txt", "", 200, nil},
		{"GET", ro + "/.snapshots/s", "", 404, nil},
		{"PUT", ro + "/x", "x", 403, nil},
		{"DELETE", ro + "/r.txt", "", 403, nil},
		{"LOCK", ro + "/r.txt", "", 403, nil},
		{"DELETE", rw + "/", "", 403, nil},
		{"DELETE", "/dav/", "", 403, nil},
		{"PUT", "/dav/x", "x", 403, nil},
		{"PUT", rw + "/copied.txt", "x", 400, []string{"Content-Range", "bytes 0-0/4"}},
		{"DELETE", rw + "/old", "", 204, nil},
	} {
		if code, body := do(c.method, c.url, c.body, c.head...); code != c.want {
			t.Errorf("%s %s: got %d %s", c.method, c.url, code, body)
		}
	}
	// a browser opens a folder
	if code, _ := do("GET", rw, ""); code != 302 {
		t.Error("no redirect", code)
	}
	write(at("rw", "a#b %<i>.txt"), "x")
	if code, body := do("GET", rw+"/", ""); code != 200 || !strings.Contains(body, `href="./a%23b%20%25%3Ci%3E.txt"`) || strings.Contains(body, "<i>.txt") || strings.Contains(body, ".recycle") || strings.Contains(body, "out2") {
		t.Error(code, body)
	}
	if code, body := do("GET", "/dav/", ""); code != 200 || !strings.Contains(body, "Read-only") {
		t.Error(code, body)
	}
	// cannot write into a read-only share
	if code, _ := do("COPY", rw+"/copied.txt", "", "Destination", "http://nas"+ro+"/x"); code < 400 {
		t.Error("copied into a read-only share", code)
	}
	if code, _ := do("MOVE", rw+"/copied.txt", "", "Destination", "http://nas"+ro+"/r.txt"); code < 400 {
		t.Error("moved into a read-only share", code)
	}
	for p, want := range map[string]string{"rw/dir/moved.txt": "hello", "rw/copied.txt": "read", "ro/r.txt": "read", "rw/.recycle/old/a.txt": "aaa"} {
		if got, _ := os.ReadFile(at(p)); string(got) != want {
			t.Error(p, string(got))
		}
	}
	if i, err := os.Stat(at("rw/.recycle/old")); err != nil || time.Since(i.ModTime()) > time.Minute {
		t.Error("recycled folder keeps its old time", err)
	}
	if _, list := do("PROPFIND", "/dav/", ""); !strings.Contains(list, rw) || !strings.Contains(list, ro) || strings.Contains(list, "r.txt") {
		t.Error(list)
	}
	if _, list := do("PROPFIND", rw+"/", "", "Depth", "infinity"); !strings.Contains(list, "page.html") || strings.Contains(list, "/out") || strings.Contains(list, "moved") {
		t.Error(list)
	}
	if _, list := do("PROPFIND", ro+"/", "", "Depth", "1"); !strings.Contains(list, "r.txt") || strings.Contains(list, "snapshots") {
		t.Error(list)
	}
}
