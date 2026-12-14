package remote

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/tsnet"

	"yesnas/internal/auth"
	"yesnas/internal/httpx"
)

// Tunnel is the state of the encrypted tunnel.
type Tunnel struct {
	On    bool   `json:"on"`
	State string `json:"state"` // off starting login approve on error
	URL   string `json:"url"`
	Auth  string `json:"auth"` // web page to log in or approve
	User  string `json:"user"` // logged-in Tailscale account
	Error string `json:"error"`
}

// tunnel is the Tailscale built into the program. It does not change the system's network settings; only devices on the same account can connect.
type tunnel struct {
	dir     string
	handler http.Handler
	changed func(Tunnel)

	mu   sync.Mutex
	now  Tunnel
	host string
	api  *local.Client
	stop context.CancelFunc
	done chan struct{}
}

func (t *tunnel) view() Tunnel {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.now
}

func (t *tunnel) name() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.host
}

func (t *tunnel) set(s Tunnel, host string) {
	t.mu.Lock()
	old := t.now
	t.now, t.host = s, host
	t.mu.Unlock()
	if old.State != s.State && t.changed != nil {
		t.changed(s)
	}
}

// start and close are guaranteed by Service not to run at the same time.
func (t *tunnel) start(ctx context.Context) {
	if t.stop != nil {
		return
	}
	ctx, t.stop = context.WithCancel(ctx)
	t.done = make(chan struct{})
	t.set(Tunnel{On: true, State: "starting"}, "")
	go func() {
		defer close(t.done)
		for ctx.Err() == nil {
			if err := t.run(ctx); err != nil && ctx.Err() == nil {
				slog.Error("tunnel", "err", err)
				t.set(Tunnel{On: true, State: "error", Error: "The tunnel didn't start. Retrying…"}, "")
			}
			select {
			case <-ctx.Done():
			case <-time.After(30 * time.Second):
			}
		}
	}()
}

func (t *tunnel) close() {
	if t.stop == nil {
		return
	}
	t.stop()
	<-t.done
	t.stop = nil
	t.set(Tunnel{State: "off"}, "")
}

// logout signs out of the account, then starts over and waits for another account to log in.
func (t *tunnel) logout(ctx context.Context) error {
	t.mu.Lock()
	api := t.api
	t.mu.Unlock()
	if api == nil {
		return errors.New("Tailscale isn't running")
	}
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := api.Logout(c); err != nil {
		slog.Error("tunnel logout", "err", err)
		return errors.New("Couldn't sign out. Check the network and try again.")
	}
	t.close()
	t.start(ctx)
	return nil
}

func (t *tunnel) run(ctx context.Context) error {
	envknob.SetNoLogsNoSupport() // do not send run logs to Tailscale
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return err
	}
	name, _ := os.Hostname()
	quiet := func(string, ...any) {}
	ts := &tsnet.Server{Dir: t.dir, Hostname: name, Logf: quiet, UserLogf: quiet}
	defer ts.Close()
	if err := ts.Start(); err != nil {
		return err
	}
	api, err := ts.LocalClient()
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.api = api
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.api = nil
		t.mu.Unlock()
	}()
	plain, err := ts.Listen("tcp", ":80")
	if err != nil {
		return err
	}
	secure, err := ts.Listen("tcp", ":443")
	if err != nil {
		return err
	}
	srv := httpx.NewServer(ctx, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := t.view().URL; r.TLS == nil && strings.HasPrefix(u, "https://") && r.Method == http.MethodGet {
			http.Redirect(w, r, u+r.URL.RequestURI(), http.StatusTemporaryRedirect)
			return
		}
		t.handler.ServeHTTP(w, r.WithContext(auth.FromTailnet(r.Context()))) // peers of this tunnel count as the home network
	}))
	defer srv.Close()
	fail := make(chan error, 2)
	serve := func(l net.Listener) { fail <- srv.Serve(l) }
	go serve(plain)
	go serve(tls.NewListener(secure, &tls.Config{GetCertificate: api.GetCertificate, NextProtos: []string{"http/1.1"}}))
	for {
		wait := 2 * time.Second
		if s, host, err := look(ctx, api); err == nil {
			t.set(s, host)
			if s.State == "on" {
				wait = 15 * time.Second
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-fail:
			return err
		case <-time.After(wait):
		}
	}
}

func look(ctx context.Context, api *local.Client) (Tunnel, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	st, err := api.StatusWithoutPeers(ctx)
	if err != nil {
		return Tunnel{}, "", err
	}
	out := Tunnel{On: true, State: "starting"}
	if st.BackendState == "Running" || st.BackendState == "NeedsMachineAuth" {
		if p, _, err := api.ProfileStatus(ctx); err == nil {
			out.User = p.UserProfile.LoginName
		}
	}
	switch st.BackendState {
	case "NeedsLogin":
		if st.AuthURL != "" {
			out.State, out.Auth = "login", st.AuthURL
		}
	case "NeedsMachineAuth":
		out.State, out.Auth = "approve", "https://login.tailscale.com/admin/machines"
	case "Running":
		if st.Self == nil {
			break
		}
		host := strings.ToLower(strings.TrimSuffix(st.Self.DNSName, "."))
		out.State, out.URL = "on", "http://"+host
		if host == "" && len(st.TailscaleIPs) > 0 {
			out.URL = "http://" + st.TailscaleIPs[0].String()
		}
		if len(st.CertDomains) > 0 {
			out.URL = "https://" + st.CertDomains[0]
		}
		return out, host, nil
	}
	return out, "", nil
}
