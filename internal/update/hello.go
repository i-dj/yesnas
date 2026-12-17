package update

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// About is what the release center is told when YesNAS starts and while it runs. It works out the city from the address the request comes from.
type About struct {
	Event    string `json:"event"` // "start", "beat" or "stop"
	Device   string `json:"device"`
	Version  string `json:"version"`
	Build    int64  `json:"build"`
	Platform string `json:"platform"`
	Channel  string `json:"channel,omitempty"`
	Lang     string `json:"lang,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	OS       string `json:"os,omitempty"`
	Model    string `json:"model,omitempty"`
}

// beat is how often a running device says it is still there; the release center counts it as offline after missing two.
const beat = 10 * time.Minute

// Hello tells the release center this device started, then that it is still running, and that it stopped when ctx ends.
// about fills in what may change while running. Development builds say nothing.
func Hello(ctx context.Context, about func(context.Context) About) {
	if Current() == 0 || Device() == "" {
		return
	}
	hello(ctx, about, time.Minute, beat)
}

func hello(ctx context.Context, about func(context.Context) About, retry, every time.Duration) {
	event, told, quiet := "start", false, false
	for {
		a := about(ctx)
		err := say(ctx, event, a)
		wait := every
		switch {
		case ctx.Err() != nil:
		case err == nil:
			event, told, quiet = "beat", true, false
		default:
			if event == "start" {
				wait = retry // the network may not be up yet after a boot
			}
			if !quiet {
				slog.Info("say hello", "err", err)
				quiet = true
			}
		}
		select {
		case <-ctx.Done():
			if told {
				bye, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
				defer cancel()
				_ = say(bye, "stop", a)
			}
			return
		case <-time.After(wait):
		}
	}
}

func say(ctx context.Context, event string, a About) error {
	a.Event, a.Device, a.Version, a.Build, a.Platform = event, Device(), Version, Current(), Platform()
	status, err := post(ctx, App, "hello", a)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("the release center replied %d", status)
	}
	return err
}
