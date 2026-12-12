package hints

import (
	"context"
	"testing"

	"yesnas/internal/events"
)

func TestExplain(t *testing.T) {
	asked := 0
	s := &Service{
		Why: func(_ context.Context, name string) string {
			if name == "mdns" {
				return "Network card not found, most likely it changed when the VM was switched"
			}
			return "The program exited on its own after starting (code 1)"
		},
		Ask: func(context.Context, events.Event) string { asked++; return "Reason from the AI" },
	}
	ev := func(level events.Level, source, msg string) events.Event {
		return events.Event{Level: level, Source: source, Message: msg}
	}
	for _, c := range []struct {
		e    events.Event
		want string
	}{
		{ev(events.Warn, "Containers", "Deleted volume ww"), ""},
		{ev(events.Info, "Containers", "x stopped"), ""},
		{ev(events.Warn, "Containers", "mdns exited unexpectedly (code 1)"), "Network card not found, most likely it changed when the VM was switched."},
		{ev(events.Warn, "Accounts", "SSH sign-in failed from 192.168.168.179, username root"), who("192.168.168.179")},
		{ev(events.Warn, "Accounts", "45.1.2.3 entered wrong passwords too many times. Sign-in paused for 30 minutes"), who("45.1.2.3")},
		{ev(events.Error, "Backup", "Backup test → OneDrive failed: Post \"https://graph\": dial tcp: i/o timeout"), "The network timed out because the other side is slow or the connection is unstable. It usually retries automatically; if this keeps happening, check the network."},
		{ev(events.Error, "Storage", "Pool a has a failed or missing drive. Replace it soon."), "The storage pool is missing a drive or a drive has failed. Your data is still there, but there's no redundancy left; if another drive fails, data will be lost. Find the drive in Storage pools, replace it, then click Repair."},
		{ev(events.Warn, "Containers", "arcane exited unexpectedly (code 1)"), "Reason from the AI"},
		{ev(events.Warn, "Containers", "arcane exited unexpectedly (code 2)"), "Reason from the AI"}, // same problem; use the recorded one
	} {
		if got := s.Explain(context.Background(), c.e); got != c.want {
			t.Errorf("%s: %q", c.e.Message, got)
		}
	}
	if asked != 1 {
		t.Error("asked", asked)
	}
}
