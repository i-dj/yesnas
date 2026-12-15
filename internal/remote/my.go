package remote

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"yesnas/internal/settings"
)

const myKey = "my"

// My reports this NAS's address to go.yesnas.com, and a user who opens that URL gets redirected here.
type My struct {
	store *settings.Store
	site  string // https://go.yesnas.com
	inner func() string
	outer func() string
	wake  chan struct{}

	mu  sync.Mutex
	cfg myConfig
	err string // the reason of the last report failure
	ok  bool   // a report has succeeded
}

type myConfig struct {
	On     *bool  `json:"on,omitempty"`
	Secret string `json:"secret"`
}

// MyView is what is seen in the settings.
type MyView struct {
	On    bool   `json:"on"`
	Ready bool   `json:"ready"`
	Error string `json:"error"`
}

// Tag is for the login page: Tag checks whether it is the one being looked for, and Link lets the browser remember it.
type Tag struct {
	Tag  string `json:"tag"`
	Link string `json:"link,omitempty"`
	OK   bool   `json:"ok,omitempty"` // a report has succeeded; the boot console uses it to show go.yesnas.com
}

func newMy(ctx context.Context, p *settings.Store) (*My, error) {
	m := &My{store: p, site: cmp.Or(os.Getenv("YESNAS_MY"), "https://go.yesnas.com"), wake: make(chan struct{}, 1)}
	if err := p.Load(ctx, myKey, &m.cfg); err != nil {
		return nil, err
	}
	if m.cfg.Secret == "" {
		b := make([]byte, 32)
		rand.Read(b)
		m.cfg.Secret = hex.EncodeToString(b)
		if err := p.Save(ctx, myKey, m.cfg); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// The two below are the same as the algorithm in go.yesnas.com and must not be changed.

func myID(secret string) string {
	h := sha256.Sum256([]byte("yesnas-id:" + secret))
	return hex.EncodeToString(h[:])[:32]
}

func myTag(id string) string {
	h := sha256.Sum256([]byte("yesnas-tag:" + id))
	return hex.EncodeToString(h[:])[:8]
}

func (m *My) enabled() bool {
	// on unless turned off in the settings, so a new NAS can be found at go.yesnas.com right away
	if m.cfg.On != nil {
		return *m.cfg.On
	}
	return true
}

func (m *My) view() MyView {
	m.mu.Lock()
	defer m.mu.Unlock()
	return MyView{On: m.enabled(), Ready: m.ok, Error: m.err}
}

// Tag is empty when not turned on; in means already logged in.
func (m *My) Tag(in bool) *Tag {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.enabled() {
		return nil
	}
	id := myID(m.cfg.Secret)
	out := &Tag{Tag: myTag(id), OK: m.ok}
	if in {
		out.Link = m.site + "/" + id
	}
	return out
}

func (m *My) set(ctx context.Context, on bool) error {
	m.mu.Lock()
	next := m.cfg
	next.On = &on
	err := m.store.Save(ctx, myKey, next)
	if err == nil {
		m.cfg, m.ok, m.err = next, false, ""
	}
	m.mu.Unlock()
	if err == nil {
		select {
		case m.wake <- struct{}{}:
		default:
		}
	}
	return err
}

type report struct {
	Secret string `json:"secret"`
	Off    bool   `json:"off,omitempty"`
	Name   string `json:"name"`
	LAN    string `json:"lan"`
	Out    string `json:"out"`
}

func (m *My) now() report {
	m.mu.Lock()
	out := report{Secret: m.cfg.Secret, Off: !m.enabled()}
	m.mu.Unlock()
	if !out.Off {
		out.Name, _ = os.Hostname()
		out.LAN, out.Out = m.inner(), m.outer()
		// a virtual machine behind its host's NAT (QEMU and VirtualBox give it 10.0.2.15) can't be reached from the network: don't list it
		if u, err := url.Parse(out.LAN); err == nil && u.Hostname() == "10.0.2.15" {
			out.LAN = ""
		}
	}
	return out
}

// run reports periodically; it reports at once when the address changes, and retries after a while on failure.
func (m *My) run(ctx context.Context) {
	var last report
	var due time.Time
	sent, fails := false, 0
	for {
		r := m.now()
		// when off, tell the other side only once right after turning off
		ready := r.Off || r.LAN != "" || r.Out != "" // right after boot the network or web page may not be ready
		if !ready || r.Off && !sent {
			last = r
		} else if r != last || time.Now().After(due) && !r.Off || time.Now().After(due) && fails > 0 {
			next, err := m.send(ctx, r)
			if ctx.Err() != nil {
				return
			}
			m.mu.Lock()
			m.ok, m.err = err == nil && !r.Off, ""
			if err != nil && !r.Off {
				m.err = "Can't reach go.yesnas.com. Trying again soon"
			}
			m.mu.Unlock()
			if err != nil {
				slog.Debug("report to my", "err", err)
				fails++
				// right after the network comes up DNS or routes may lag behind, so start retrying quickly
				next = min(5*time.Second<<min(fails-1, 7), 10*time.Minute)
			} else {
				fails, sent = 0, !r.Off
			}
			last, due = r, time.Now().Add(next)
		}
		wait := 30 * time.Second
		if !ready {
			wait = 3 * time.Second
		} else if left := time.Until(due); fails > 0 && left < wait {
			wait = max(left, time.Second)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-time.After(wait):
		}
	}
}

// IPv4 only: the other side judges whether it is the same network by the public IPv4.
var myClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp4", addr)
	}},
	// the key does not follow redirects elsewhere
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (m *My) send(ctx context.Context, r report) (time.Duration, error) {
	b, _ := json.Marshal(r)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.site+"/api/report", bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "YesNAS")
	res, err := myClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status %d", res.StatusCode)
	}
	var out struct{ Next int }
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&out); err != nil || out.Next <= 0 {
		return 0, errors.Join(errors.New("unexpected reply"), err)
	}
	return time.Duration(min(max(out.Next, 60), 3600)) * time.Second, nil
}
