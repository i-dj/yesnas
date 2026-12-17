package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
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

func TestSend(t *testing.T) {
	var paths []string
	var last Feedback
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path != "/v1/yesnas/feedback" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		last = Feedback{}
		_ = json.NewDecoder(r.Body).Decode(&last)
		w.WriteHeader(http.StatusCreated)
	}))
	defer fake.Close()
	oldServer, oldBuild := server, Build
	defer func() { server, Build = oldServer, oldBuild }()
	server = fake.URL

	var r Reports
	Build = "0"
	if err := r.Send(context.Background(), Feedback{Message: "x"}); err != nil || len(paths) != 0 {
		t.Fatal("development builds don't report")
	}
	Build = "7"
	if err := r.Send(context.Background(), Feedback{Kind: "error", Message: "x", User: "jay"}); err != nil || last.User != "jay" || last.Build != 7 {
		t.Fatalf("%v %+v", err, last)
	}
	// an app the release center doesn't know ends up under YesNAS
	if err := r.Send(context.Background(), Feedback{App: "other", Kind: "error", Message: "y", Version: "1.0"}); err != nil || last.Message != "other: y" || last.Build != 7 {
		t.Fatalf("%v %+v", err, last)
	}
	if err := r.Send(context.Background(), Feedback{App: "../x", Message: "z"}); err != nil || len(paths) != 3 {
		t.Fatalf("a bad app name must not be sent: %v", paths)
	}
}
