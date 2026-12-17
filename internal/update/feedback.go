package update

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Feedback is a problem reported to the release center. It works out the country and city from the address the request comes from.
type Feedback struct {
	App       string `json:"-"`    // empty is YesNAS; otherwise an embedded app, by its name in the release center
	Kind      string `json:"kind"` // "404", "error", or "feedback" for something a person wrote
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

	written = "feedback" // the kind of what a person wrote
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

// maxWaiting is how many reports are kept while the release center can't be reached
const maxWaiting = 200

// waiting is a report on its way, with when it happened
type waiting struct {
	App  string    `json:"app"`
	At   time.Time `json:"at"`
	F    Feedback  `json:"report"`
	same string    // what it is about, so a repeat isn't kept twice
}

// Reports sends feedback in the background, leaving out repeats so one fault can't flood the release center.
// What can't be sent because the network is down is kept, over a restart too, and goes out together once the release center answers again. Nobody is told about either.
type Reports struct {
	File string // where the ones not sent yet are kept; empty is in memory only

	mu   sync.Mutex
	sent map[string]time.Time
	list []*waiting
	wake chan struct{}
}

// due says whether this one should be sent now, and remembers it.
func (r *Reports) due(key string, now time.Time) bool {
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

func about(app string, f Feedback) string {
	what := f.Message
	if f.Kind == "404" {
		what = f.URL
	}
	return app + "\n" + f.Kind + "\n" + f.User + "\n" + what
}

// Add takes a report and returns at once; Run sends it. Development builds don't report.
func (r *Reports) Add(f Feedback) {
	if Current() == 0 || f.Message == "" || f.App != "" && !appID.MatchString(f.App) {
		return
	}
	f.Message, f.Detail, f.URL = hide(f.Message), hide(f.Detail), hide(f.URL)
	f.Platform, f.Device = Platform(), Device()
	if f.App == "" || f.App == App {
		f.App, f.Version, f.Build = App, Version, Current()
	}
	now := time.Now()
	w := &waiting{App: f.App, At: now, F: f, same: about(f.App, f)}
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.list, func(x *waiting) bool { return x.same == w.same }) || f.Kind != written && !r.due(w.same, now) {
		return
	}
	r.list = append(r.list, w)
	if len(r.list) > maxWaiting { // the oldest problem goes, then the oldest of what people wrote
		at := max(0, slices.IndexFunc(r.list, func(x *waiting) bool { return x.F.Kind != written }))
		r.list = slices.Delete(r.list, at, at+1)
	}
	r.save()
	select {
	case r.waker() <- struct{}{}:
	default:
	}
}

// waker is told when there is something new; call with mu held.
func (r *Reports) waker() chan struct{} {
	if r.wake == nil {
		r.wake = make(chan struct{}, 1)
	}
	return r.wake
}

// Run sends reports as they come, the ones left from before first, until ctx ends.
func (r *Reports) Run(ctx context.Context) {
	if Current() == 0 {
		return
	}
	r.run(ctx, time.Minute, 10*time.Minute)
}

func (r *Reports) run(ctx context.Context, retry, most time.Duration) {
	r.load()
	r.mu.Lock()
	wake := r.waker()
	r.mu.Unlock()
	wait := retry
	for {
		var again <-chan time.Time
		if err := r.flush(ctx); err == nil {
			wait = retry
		} else {
			if wait == retry && ctx.Err() == nil {
				slog.Info("reports will be sent later", "err", err)
			}
			again = time.After(wait)
			wait = min(wait*2, most)
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-again:
		}
	}
}

// flush sends everything that is waiting, oldest first, and stops at the first one that doesn't get through.
func (r *Reports) flush(ctx context.Context) error {
	for {
		r.mu.Lock()
		if len(r.list) == 0 {
			r.mu.Unlock()
			return nil
		}
		w := r.list[0]
		r.mu.Unlock()
		if err := w.send(ctx); err != nil {
			return err
		}
		r.mu.Lock()
		r.list = slices.DeleteFunc(r.list, func(x *waiting) bool { return x == w })
		r.save()
		r.mu.Unlock()
	}
}

// send gives an error when it should be tried again later.
func (w *waiting) send(ctx context.Context) error {
	f := w.F
	if time.Since(w.At) > again { // the release center goes by when it arrives
		f.Detail = strings.TrimSpace(f.Detail + "\n\nHappened " + w.At.UTC().Format("2006-01-02 15:04 UTC") + ", sent later")
	}
	status, err := post(ctx, w.App, "feedback", f)
	if status == http.StatusNotFound && w.App != App {
		// the release center doesn't have this app: file it under YesNAS
		f.Message, f.Version, f.Build = w.App+": "+f.Message, Version, Current()
		status, err = post(ctx, App, "feedback", f)
	}
	switch {
	case err != nil:
		return err
	case status < 300:
		return nil
	case status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity:
		slog.Info("the release center doesn't take a report", "status", status) // nor will it later
		return nil
	}
	return fmt.Errorf("the release center replied %d", status)
}

// save keeps what is waiting on disk; call with mu held.
func (r *Reports) save() {
	if r.File == "" {
		return
	}
	if len(r.list) == 0 {
		_ = os.Remove(r.File)
		return
	}
	b, err := json.Marshal(r.list)
	if err == nil {
		_ = os.MkdirAll(filepath.Dir(r.File), 0o700)
		if err = os.WriteFile(r.File+".new", b, 0o600); err == nil {
			err = os.Rename(r.File+".new", r.File)
		}
	}
	if err != nil {
		slog.Info("keep reports", "err", err)
	}
}

// load puts the ones left from before in front.
func (r *Reports) load() {
	if r.File == "" {
		return
	}
	b, err := os.ReadFile(r.File)
	if err != nil {
		return
	}
	var old []*waiting
	if json.Unmarshal(b, &old) != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fresh := r.list
	r.list = nil
	for _, w := range slices.Concat(old, fresh) {
		if w == nil || w.F.Message == "" {
			continue
		}
		w.same = about(w.App, w.F)
		if !slices.ContainsFunc(r.list, func(x *waiting) bool { return x.same == w.same }) {
			r.list = append(r.list, w)
		}
	}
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
