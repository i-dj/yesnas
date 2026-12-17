package update

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// reachFor is how long an answer about the release center being reachable is reused, so opening menus doesn't keep asking
const reachFor = 15 * time.Second

// Reach says whether the release center can be reached.
type Reach struct {
	mu sync.Mutex
	at time.Time
	ok bool
}

// Online asks the release center, or reuses a recent answer. Development builds don't report, so for them it is always no.
func (r *Reach) Online(ctx context.Context) bool {
	if Current() == 0 {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.at.IsZero() || time.Since(r.at) > reachFor {
		r.ok = reachable(context.WithoutCancel(ctx)) // the answer is for everyone, also when this one left
		r.at = time.Now()
	}
	return r.ok
}

func reachable(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, server+"/favicon.ico", nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultTransport.RoundTrip(req) // any answer will do, so redirects aren't followed
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return res.StatusCode < http.StatusInternalServerError
}
