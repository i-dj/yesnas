package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMyID(t *testing.T) { // same as in yesnas-go/test/core.test.ts
	if x := myID(strings.Repeat("ab", 32)); x != "89fa2e2ba1c28aa743f90ed849184443" {
		t.Error(x)
	}
}

func TestMyRun(t *testing.T) {
	got := make(chan report, 9)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var x report
		json.NewDecoder(r.Body).Decode(&x)
		got <- x
		w.Write([]byte(`{"next":600}`))
	}))
	defer srv.Close()
	on := true
	m := &My{site: srv.URL, cfg: myConfig{On: &on, Secret: "s"}, wake: make(chan struct{}, 1), inner: func() string { return "http://192.168.1.2:80" }, outer: func() string { return "" }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.run(ctx); close(done) }()
	if x := <-got; x.Off || x.LAN != "http://192.168.1.2:80" {
		t.Error(x)
	}
	for !m.view().Ready {
		time.Sleep(time.Millisecond)
	}
	if m.Tag(false).Link != "" || m.Tag(true).Link == "" {
		t.Error("no URL without signing in")
	}
	m.wake <- struct{}{} // no change; do not report again
	off := false
	m.mu.Lock()
	m.cfg.On = &off
	m.mu.Unlock()
	m.wake <- struct{}{}
	if x := <-got; !x.Off || x.LAN != "" {
		t.Error("should tell the server when turned off", x)
	}
	if m.Tag(true) != nil {
		t.Error("turned off")
	}
	cancel()
	<-done
	if len(got) != 0 {
		t.Error("reported too often")
	}
}

func TestMySilent(t *testing.T) { // turned off and never reported before: nothing is sent
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("should not report") }))
	defer srv.Close()
	off := false
	m := &My{site: srv.URL, cfg: myConfig{On: &off}, wake: make(chan struct{}, 1)}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	m.run(ctx)
}

func TestMyOnByDefault(t *testing.T) { // never set: it is on
	if !(&My{}).enabled() {
		t.Error("should be on when never set")
	}
	off := false
	if (&My{cfg: myConfig{On: &off}}).enabled() {
		t.Error("should stay off when turned off")
	}
}
