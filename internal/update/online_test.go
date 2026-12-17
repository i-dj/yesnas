package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOnline(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(http.StatusNotFound)
	}))
	oldServer, oldBuild := server, Build
	defer func() { server, Build = oldServer, oldBuild }()
	server, Build = srv.URL, "0"
	ctx := context.Background()
	var r Reach
	if r.Online(ctx) || asked != 0 {
		t.Fatal("development builds don't ask")
	}
	Build = "7"
	if !r.Online(ctx) || !r.Online(ctx) || asked != 1 {
		t.Fatal("online, asked", asked)
	}
	srv.Close()
	if !r.Online(ctx) {
		t.Fatal("a recent answer is reused")
	}
	r.at = time.Now().Add(-time.Minute)
	if r.Online(ctx) {
		t.Fatal("offline")
	}
}
