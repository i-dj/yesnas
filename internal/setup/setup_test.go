package setup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"yesnas/internal/storage"
)

func TestCheck(t *testing.T) {
	for _, x := range []struct {
		c  choice
		ok bool
	}{
		{choice{Mode: "disk", Disk: "sda"}, true},
		{choice{Mode: "disk"}, false},
		{choice{Mode: "memory"}, false},
		{choice{Mode: "usb", Where: "stick"}, true},
		{choice{Mode: "usb", Where: "new"}, false},
		{choice{Mode: "x", Where: "stick"}, false},
	} {
		if (x.c.check() == nil) != x.ok {
			t.Errorf("%+v", x.c)
		}
	}
}

func TestClosed(t *testing.T) {
	mux := http.NewServeMux()
	fresh, live := false, "temporary"
	s := New(func(context.Context) bool { return fresh }, func() string { return live }, storage.New(nil, nil, nil), nil)
	s.Routes(mux)
	get := func(method, path, body string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code
	}
	// neither is visible with an account or on a non-USB-stick system
	if get("GET", "/api/v1/auth/wizard", "") != http.StatusForbidden {
		t.Error("already has an account")
	}
	fresh, live = true, ""
	if get("GET", "/api/v1/auth/wizard", "") != http.StatusForbidden {
		t.Error("not a USB-stick system")
	}
	if get("POST", "/api/v1/setup", `{"mode":"disk","disk":"sda"}`) != http.StatusConflict {
		t.Error("not a USB-stick system, so it can't start")
	}
}

func TestDo(t *testing.T) {
	var calls []string
	s := New(nil, nil, storage.New(nil, nil, nil), nil)
	s.ask = func(_ context.Context, action string, body []byte, out any) error {
		calls = append(calls, action+string(body))
		if action == "bad" {
			return errors.New("x")
		}
		return json.Unmarshal([]byte(`{"id":"new-id"}`), out)
	}
	c := choice{Mode: "usb", Where: "stick", Name: "A"}
	s.job = &job{Steps: c.steps()}
	if err := s.do(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	want := []string{`runmode{"mode":"usb"}`, `stick{"name":"A"}`, `system{"pool":"new-id"}`}
	if !slices.Equal(calls, want) || s.job.Step != 2 {
		t.Error(calls, s.job.Step)
	}
}
