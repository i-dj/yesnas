package update

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// Feedback is a problem reported to the release center. It works out the country and city from the address the request comes from.
type Feedback struct {
	App       string `json:"-"`    // empty is YesNAS; otherwise an embedded app, by its name in the release center
	Kind      string `json:"kind"` // "404" or "error"
	Message   string `json:"message"`
	Detail    string `json:"detail,omitempty"` // such as the stack
	URL       string `json:"url,omitempty"`
	Status    int    `json:"status,omitempty"`
	User      string `json:"user,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	Version   string `json:"version,omitempty"`
	Build     int64  `json:"build,omitempty"`
	Platform  string `json:"platform,omitempty"`
	Device    string `json:"device,omitempty"`
}

const (
	again   = 10 * time.Minute // the same problem is sent once in this time
	perHour = 60
)

var (
	appID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	// values in addresses that let someone in
	secret = regexp.MustCompile(`(?i)([?&](?:[a-z_-]*(?:token|secret|password|key|sig|signature|auth)|code|state|ticket|pw)=)[^&#\s"']+`)
	login  = regexp.MustCompile(`(://)[^/@\s]+@`)
)

func hide(s string) string {
	return login.ReplaceAllString(secret.ReplaceAllString(s, "${1}***"), "$1")
}

// Reports sends feedback, leaving out repeats so one fault can't flood the release center.
type Reports struct {
	mu   sync.Mutex
	sent map[string]time.Time
}

// due says whether this one should be sent now, and remembers it.
func (r *Reports) due(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, t := range r.sent {
		if now.Sub(t) > time.Hour {
			delete(r.sent, k)
		}
	}
	if t, ok := r.sent[key]; ok && now.Sub(t) < again || !ok && len(r.sent) >= perHour {
		return false
	}
	if r.sent == nil {
		r.sent = map[string]time.Time{}
	}
	r.sent[key] = now
	return true
}

// Send reports a problem. Development builds don't report.
func (r *Reports) Send(ctx context.Context, f Feedback) error {
	if Current() == 0 || f.Message == "" || f.App != "" && !appID.MatchString(f.App) {
		return nil
	}
	f.Message, f.Detail, f.URL = hide(f.Message), hide(f.Detail), hide(f.URL)
	about := f.Message
	if f.Kind == "404" {
		about = f.URL
	}
	if !r.due(f.App+"\n"+f.Kind+"\n"+f.User+"\n"+about, time.Now()) {
		return nil
	}
	f.Platform, f.Device = Platform(), Device()
	if f.App == "" || f.App == App {
		f.App, f.Version, f.Build = App, Version, Current()
	}
	status, err := post(ctx, f.App, "feedback", f)
	if status == http.StatusNotFound && f.App != App {
		// the release center doesn't have this app: file it under YesNAS
		f.Message = f.App + ": " + f.Message
		f.App, f.Version, f.Build = App, Version, Current()
		status, err = post(ctx, f.App, "feedback", f)
	}
	if err == nil && status >= 300 {
		err = fmt.Errorf("the release center replied %d", status)
	}
	return err
}

// post sends v to one of an app's endpoints in the release center and returns the status.
func post(ctx context.Context, app, endpoint string, v any) (int, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/v1/"+app+"/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<10))
	return res.StatusCode, nil
}
