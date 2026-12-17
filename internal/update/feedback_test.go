package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHide(t *testing.T) {
	for in, want := range map[string]string{
		"http://nas/#/files?path=/a b&x=1":          "http://nas/#/files?path=/a b&x=1",
		"http://nas/cb?code=abc&state=def#/x":       "http://nas/cb?code=***&state=***#/x",
		"GET /dl?access_token=abc&n=1 failed":       "GET /dl?access_token=***&n=1 failed",
		"https://me:pw@nas.example.com/a":           "https://nas.example.com/a",
		"http://nas/#/app/photos/search/a@b.com?q=": "http://nas/#/app/photos/search/a@b.com?q=",
	} {
		if got := hide(in); got != want {
			t.Errorf("hide(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDue(t *testing.T) {
	var r Reports
	now := time.Now()
	if !r.due("a", now) || r.due("a", now.Add(time.Minute)) || !r.due("a", now.Add(11*time.Minute)) {
		t.Error("the same problem should be sent once in ten minutes")
	}
	for i := range perHour {
		r.due(strconv.Itoa(i), now.Add(11*time.Minute))
	}
	if r.due("one more", now.Add(12*time.Minute)) || !r.due("one more", now.Add(2*time.Hour)) {
		t.Error("only so many an hour")
	}
}

// fakeCenter stands in for the release center; it answers with status and remembers what arrived
type fakeCenter struct {
	mu     sync.Mutex
	status int
	got    []Feedback
	paths  []string
}

func (c *fakeCenter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paths = append(c.paths, r.URL.Path)
	switch {
	case c.status != 0:
		w.WriteHeader(c.status)
	case r.URL.Path != "/v1/yesnas/feedback":
		w.WriteHeader(http.StatusNotFound)
	default:
		var f Feedback
		_ = json.NewDecoder(r.Body).Decode(&f)
		c.got = append(c.got, f)
		w.WriteHeader(http.StatusCreated)
	}
}

func (c *fakeCenter) set(status int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.status = status
}

func (c *fakeCenter) messages() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var l []string
	for _, f := range c.got {
		l = append(l, f.Message)
	}
	return strings.Join(l, ",")
}

func center(t *testing.T) *fakeCenter {
	c := &fakeCenter{}
	srv := httptest.NewServer(c)
	oldServer, oldBuild := server, Build
	server, Build = srv.URL, "7"
	t.Cleanup(func() {
		srv.Close()
		server, Build = oldServer, oldBuild
	})
	return c
}

func TestSend(t *testing.T) {
	c := center(t)
	ctx := context.Background()
	var r Reports
	Build = "0"
	if r.Add(Feedback{Kind: "error", Message: "x"}); len(r.list) != 0 {
		t.Fatal("development builds don't report")
	}
	Build = "7"
	r.Add(Feedback{Kind: "error", Message: "x", User: "jay"})
	r.Add(Feedback{App: "other", Kind: "error", Message: "y", Version: "1.0"})
	r.Add(Feedback{App: "../x", Message: "z"})
	if err := r.flush(ctx); err != nil {
		t.Fatal(err)
	}
	// an app the release center doesn't know ends up under YesNAS; a bad app name isn't sent
	if c.messages() != "x,other: y" || c.got[0].User != "jay" || c.got[0].Build != 7 || c.got[1].Build != 7 || len(c.paths) != 3 {
		t.Fatalf("%+v %v", c.got, c.paths)
	}
	// the same problem again is left out, the same words from a person aren't
	for range 2 {
		r.Add(Feedback{Kind: "error", Message: "x", User: "jay"})
		r.Add(Feedback{Kind: "feedback", Message: "nice", User: "jay"})
		_ = r.flush(ctx)
	}
	if c.messages() != "x,other: y,nice,nice" {
		t.Fatal(c.messages())
	}
	// one the release center will never take doesn't hold up the rest
	c.set(http.StatusBadRequest)
	r.Add(Feedback{Kind: "error", Message: "odd"})
	if err := r.flush(ctx); err != nil || len(r.list) != 0 {
		t.Fatal(err, len(r.list))
	}
}

// While the release center can't be reached reports are kept, over a restart too, and then go out together in order.
func TestOffline(t *testing.T) {
	c := center(t)
	c.set(http.StatusBadGateway)
	file := filepath.Join(t.TempDir(), "state", "reports.json")
	ctx, stop := context.WithCancel(context.Background())
	first := Reports{File: file}
	done := make(chan struct{})
	go func() { first.run(ctx, 5*time.Millisecond, 10*time.Millisecond); close(done) }()
	first.Add(Feedback{Kind: "error", Message: "one"})
	first.Add(Feedback{Kind: "error", Message: "one"})
	first.Add(Feedback{Kind: "feedback", Message: "two"})
	time.Sleep(50 * time.Millisecond)
	stop()
	<-done
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal(st, err)
	}

	ctx, stop = context.WithCancel(context.Background())
	defer stop()
	next := Reports{File: file}
	next.load()
	next.list[0].At = time.Now().Add(-time.Hour)
	next.save()
	next.list = nil
	go next.run(ctx, 5*time.Millisecond, 10*time.Millisecond)
	time.Sleep(30 * time.Millisecond)
	if c.messages() != "" {
		t.Fatal("nothing can have arrived yet")
	}
	c.set(0)
	for range 200 {
		if _, err := os.Stat(file); os.IsNotExist(err) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if c.messages() != "one,two" || !strings.Contains(c.got[0].Detail, "sent later") || c.got[1].Detail != "" {
		t.Fatalf("%+v", c.got)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("the file should be gone once everything is sent")
	}
}

func TestFull(t *testing.T) {
	center(t)
	var r Reports
	r.Add(Feedback{Kind: "feedback", Message: "keep me"})
	for i := range maxWaiting + 50 {
		r.sent = nil
		r.Add(Feedback{Kind: "error", Message: "e" + strconv.Itoa(i)})
	}
	if len(r.list) != maxWaiting || r.list[0].F.Message != "keep me" || r.list[1].F.Message != "e51" {
		t.Fatal(len(r.list), r.list[0].F.Message, r.list[1].F.Message)
	}
}
