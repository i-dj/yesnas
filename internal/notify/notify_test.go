package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yesnas/internal/events"
)

func TestPick(t *testing.T) {
	var cfg Config
	cfg.Events.Login, cfg.Events.Backup = true, true
	for _, c := range []struct {
		level       events.Level
		source, msg string
		ok, urgent  bool
	}{
		{events.Error, "Storage", "Pool a has a failed or missing drive. Replace it soon.", true, true},
		{events.Warn, "Storage", "a is running out of space (over 90% used)", false, false},
		{events.Info, "Accounts", "dj signed in to SSH from 1.2.3.4", true, false},
		{events.OK, "Accounts", "Created admin dj", false, false},
		{events.Info, "System", "3 system updates are available", false, false},
		{events.Error, "Containers", "x", false, false},
		{events.Info, "Backup", "Started backing up Photos", true, false},
		{events.OK, "Backup", "Photos → Pool 2 complete · Incremental 1.2 GB", true, false},
		{events.Error, "Backup", "Photos → Pool 2 failed: Stopped", true, false},
		{events.Info, "Backup", "Created task Photos", false, false},
	} {
		m, ok := pick(cfg, events.Event{Level: c.level, Source: c.source, Message: c.msg})
		if ok != c.ok || ok && m.Urgent != c.urgent {
			t.Errorf("%+v: %v %+v", c, ok, m)
		}
	}
}

func TestSleeping(t *testing.T) {
	for h, want := range map[int]bool{22: false, 23: true, 0: true, 6: true, 7: false, 12: false} {
		if sleeping(time.Date(2026, 1, 1, h, 0, 0, 0, time.UTC)) != want {
			t.Error(h)
		}
	}
}

func TestPost(t *testing.T) {
	reply := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(reply)) }))
	for body, ok := range map[string]bool{"": true, "ok": true, `{"code":200}`: true, `{"errcode":93000,"errmsg":"invalid"}`: false, `{"ok":false}`: false} {
		reply = body
		if err := post(context.Background(), s.URL, nil); (err == nil) != ok {
			t.Errorf("%q: %v", body, err)
		}
	}
	s.Close()
	if err := post(context.Background(), s.URL+"/secret", nil); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("leaks the address: %v", err)
	}
}
