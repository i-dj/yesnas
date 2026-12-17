package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestHello(t *testing.T) {
	if Device() == "" {
		t.Skip("no machine-id")
	}
	var mu sync.Mutex
	var events []string
	var last About
	fail := true // the network is down at first
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			fail = false
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		last = About{}
		_ = json.NewDecoder(r.Body).Decode(&last)
		if r.URL.Path != "/v1/yesnas/hello" {
			t.Errorf("path %s", r.URL.Path)
		}
		events = append(events, last.Event)
	}))
	defer fake.Close()
	oldServer, oldBuild := server, Build
	defer func() { server, Build = oldServer, oldBuild }()
	server, Build = fake.URL, "7"

	ctx, stop := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer stop()
	hello(ctx, func(context.Context) About { return About{Lang: "zh"} }, 10*time.Millisecond, 60*time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(events) < 3 || events[0] != "start" || events[1] != "beat" || events[len(events)-1] != "stop" || slices.Index(events[1:], "start") >= 0 {
		t.Errorf("events %v", events)
	}
	if last.Build != 7 || last.Lang != "zh" || last.Device != Device() {
		t.Errorf("%+v", last)
	}

	n := len(events)
	Build = "0"
	mu.Unlock()
	Hello(context.Background(), nil) // returns at once
	mu.Lock()
	if len(events) != n {
		t.Error("development builds say nothing")
	}
}
