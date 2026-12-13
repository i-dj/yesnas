package files

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadReplace(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("old"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "Photos"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "Photos", "b.txt"), []byte("old"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Photos", "keep.txt"), []byte("keep"), 0o644)
	u := newUploads(nil, &fakeJobs{}, func(context.Context, string) {})
	mux := http.NewServeMux()
	u.routes(mux)
	put := func(id string, n int, body string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("PUT", fmt.Sprintf("%s/%s/%d?offset=0", upBase, id, n), strings.NewReader(body)))
		return w.Code
	}
	id, _, err := u.open(wanted{Dir: dir, Files: []*piece{{Name: "a.txt", Size: 3}, {Name: "Photos/b.txt", Size: 3}}, Replace: []string{"a.txt", "Photos"}})
	if err != nil || put(id, 0, "new") != 204 || put(id, 1, "NEW") != 204 {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.txt": "new", "Photos/b.txt": "NEW", "Photos/keep.txt": "keep"} {
		if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != want {
			t.Error(name, string(got))
		}
	}
	if exists(filepath.Join(dir, "a 2.txt")) || exists(filepath.Join(dir, "Photos 2")) {
		t.Error("added a number instead of replacing")
	}
}
