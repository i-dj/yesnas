package sharing

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/webdav"

	"yesnas/internal/auth"
	"yesnas/internal/i18n"
)

// who has a personal folder and whether they can write: administrators always; members depend on their "Files" permission, group grants count too
func TestPersonalOf(t *testing.T) {
	d := doc{Groups: []Group{{ID: "g", Members: []int64{4}, Perm: auth.Perm{Apps: map[string]int{"files": auth.Edit}}}}}
	for _, c := range []struct {
		u     auth.User
		want  string
		write bool
	}{
		{auth.User{ID: 1, Name: "admin", Role: auth.Admin}, "/b/admin", true},
		{auth.User{ID: 2, Name: "ro", Role: auth.Member, Perm: auth.Own{Apps: map[string]int{"files": auth.View}}}, "/b/ro", false},
		{auth.User{ID: 3, Name: "none", Role: auth.Member}, "", false},
		{auth.User{ID: 4, Name: "grp", Role: auth.Member}, "/b/grp", true},
		{auth.User{ID: 5, Name: "..", Role: auth.Admin}, "", false},
		{auth.User{ID: 6, Name: "a/b", Role: auth.Admin}, "", false},
	} {
		dir, write := d.personalOf("/b", c.u)
		if dir != c.want || write != c.write {
			t.Errorf("%s: %q %v", c.u.Name, dir, write)
		}
	}
	if dir, _ := d.personalOf("", auth.User{Name: "admin", Role: auth.Admin}); dir != "" {
		t.Error("no base")
	}
}

// the level holding personal folders is hidden in a share: cannot be listed, opened or written; the user's own "My Files" is read and written per permission
func TestDAVPersonal(t *testing.T) {
	const pd = i18n.DiskPersonal
	pe := url.PathEscape(pd)
	root := t.TempDir()
	for p, text := range map[string]string{"pub/a.txt": "a", pd + "/www/mine.txt": "m", pd + "/admin/secret.txt": "s", pd + "x/b.txt": "b"} {
		p = filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../"+pd+"/admin", filepath.Join(root, "pub", "link")); err != nil {
		t.Fatal(err)
	}
	for _, write := range []bool{false, true} {
		fsys := tree{{name: "Data", path: root, write: true, hide: pd}, {id: personalID, name: personalName, path: filepath.Join(root, pd, "www"), write: write}}
		do := func(method, url, body string) (int, string) {
			r := httptest.NewRequest(method, "http://nas"+url, strings.NewReader(body))
			r.Header.Set("Depth", "1")
			w := httptest.NewRecorder()
			fsys.serve(w, r, webdav.NewMemLS())
			return w.Code, w.Body.String()
		}
		data, mine := "/dav/Data", "/dav/"+url.PathEscape(personalName)
		if _, body := do("PROPFIND", data+"/", ""); strings.Contains(body, pe+"/") || !strings.Contains(body, "pub") || !strings.Contains(body, pe+"x") {
			t.Error("listing should hide the personal folder but keep its look-alike:", body)
		}
		if _, body := do("PROPFIND", data+"/pub/", ""); strings.Contains(body, "link") || !strings.Contains(body, "a.txt") {
			t.Error("listing should hide link:", body)
		}
		if _, body := do("GET", data+"/", ""); strings.Contains(body, ">"+pd+"<") {
			t.Error("page shows the personal folder")
		}
		for _, c := range []struct{ method, url string }{
			{"GET", data + "/" + pe + "/admin/secret.txt"},
			{"PROPFIND", data + "/" + pe + "/"},
			{"GET", data + "/" + pe + "/"},
			{"PUT", data + "/" + pe + "/admin/x.txt"},
			{"DELETE", data + "/" + pe + "/admin/secret.txt"},
			{"MKCOL", data + "/" + pe + "/new"},
			{"GET", mine + "/../Data/" + pe + "/admin/secret.txt"},
			{"GET", mine + "/..%2Fadmin/secret.txt"},
			{"GET", data + "/pub/link/secret.txt"},
			{"PROPFIND", data + "/pub/link/"},
			{"PUT", data + "/pub/link/x.txt"},
		} {
			if code, body := do(c.method, c.url, "x"); code < 400 || strings.Contains(body, "s") && c.method == "GET" && body == "s" {
				t.Errorf("%s %s: %d %q", c.method, c.url, code, body)
			}
		}
		if _, err := os.Stat(filepath.Join(root, pd, "admin", "secret.txt")); err != nil {
			t.Fatal("secret was removed")
		}
		if code, body := do("GET", mine+"/mine.txt", ""); code != 200 || body != "m" {
			t.Errorf("read own: %d %q", code, body)
		}
		code, _ := do("PUT", mine+"/new.txt", "n")
		if write != (code == 201) {
			t.Errorf("write=%v: PUT %d", write, code)
		}
		_, err := os.Stat(filepath.Join(root, pd, "www", "new.txt"))
		if write != (err == nil) {
			t.Errorf("write=%v: file %v", write, err)
		}
		os.Remove(filepath.Join(root, pd, "www", "new.txt"))
	}
}
