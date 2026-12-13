package backup

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yesnas/internal/sharing"
)

// Like OneDrive: the file was received, yet it often says conflict.
func TestFlaky(t *testing.T) {
	if os.Getenv("YESNAS_TEST_REMOTE") != "" {
		t.Skip()
	}
	wait := pause
	pause = func(ctx context.Context, _ time.Duration) bool { return ctx.Err() == nil }
	t.Cleanup(func() { pause = wait })
	s := testCloud(t)
	back, _ := url.Parse("http://127.0.0.1:18223")
	var puts atomic.Int32
	proxy := httputil.NewSingleHostReverseProxy(back)
	proxy.ModifyResponse = func(r *http.Response) error {
		if r.Request.Method == http.MethodPut && puts.Add(1)%3 != 0 {
			r.StatusCode, r.Status = 409, "409 Conflict"
		}
		return nil
	}
	front := httptest.NewServer(proxy)
	t.Cleanup(front.Close)
	conf := filepath.Join(t.TempDir(), "rclone.conf")
	write(t, conf, "[r]\ntype = webdav\nvendor = other\nurl = "+front.URL+"\n")
	s.Configure = func(context.Context, string, string) (string, string, error) { return conf, "r:", nil }
	a := t.TempDir()
	s.vols = &fakeVols{{Pool: "a", Path: a}}
	s.Net = func() []sharing.Volume { return []sharing.Volume{{Pool: "n", Path: "/none", Kind: "webdav"}} }
	if _, err := s.tryCloud(&s.Net()[0], "x"); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(a, "Photos")
	for i := range 20 {
		write(t, fmt.Sprintf("%s/%d", src, i), strings.Repeat("a", i))
	}
	j := Job{ID: "1", Folder: "job-1", Srcs: []string{src}, Mode: "inc", Versions: 3}
	for n := range 2 {
		r, err := s.copyTo(t.Context(), j, Dest{Vol: "n", Dir: "x"}, func(float64, int64) {})
		if err != nil || len(r.vers) != n+1 {
			t.Fatal(r, err)
		}
		t.Log(r.note, puts.Load())
		later := time.Now().Add(time.Hour)
		write(t, src+"/5", "bbbbb")
		_ = os.Chtimes(src+"/5", later, later)
	}
	c, err := s.dial(t.Context(), &s.Net()[0], "x/job-1")
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	if b, err := c.run(t.Context(), nil, "cat", c.at(latest, "Photos", "5")); string(b) != "bbbbb" {
		t.Fatal(string(b), err)
	}
}
