package netfs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// about is what the web side records: when it was created, and which account a cloud drive is logged in with.
type about struct {
	Created int64  `json:"created"` // milliseconds, 0 means unknown
	Account string `json:"account"`
}

const aboutKey = "net.about"

// Shown is for the web page to display.
type Shown struct {
	Mount
	about
}

type Prefs interface {
	Load(ctx context.Context, key string, v any) error
	Save(ctx context.Context, key string, v any) error
}

// note changes a record and saves it.
func (s *Service) note(ctx context.Context, id string, f func(*about)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(ctx)
	a := s.known[id]
	f(&a)
	s.known[id] = a
	s.keep(ctx)
}

/* Everything below must hold mu first */

func (s *Service) open(ctx context.Context) {
	if s.known != nil {
		return
	}
	known := map[string]about{}
	if err := s.prefs.Load(ctx, aboutKey, &known); err != nil {
		slog.Warn("load mounts about", "err", err)
	}
	s.known = known
}

func (s *Service) keep(ctx context.Context) {
	if err := s.prefs.Save(ctx, aboutKey, s.known); err != nil {
		slog.Warn("save mounts about", "err", err)
	}
}

// show fills in the creation time and account. For those created earlier, look it up once in the log.
func (s *Service) show(ctx context.Context, list []Mount) []Shown {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open(ctx)
	out, found := []Shown{}, false
	for _, m := range list {
		a, ok := s.known[m.ID]
		if !ok {
			if t, err := s.since(ctx, "Saved network storage "+m.Name, "Removed network storage "+m.Name); err == nil {
				a.Created, found = t, true
				s.known[m.ID] = a
			}
		}
		out = append(out, Shown{m, a})
	}
	if found {
		s.keep(ctx)
	}
	return out
}

// Where is where a network storage actually is: the server is the same when the same server or account is mounted twice. If self is set, it is this NAS.
func (s *Service) Where(id string) (server, dir string, self bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	for _, m := range all(ctx) {
		if m.ID != id {
			continue
		}
		if _, ok := whoami[m.Kind]; ok {
			s.mu.Lock()
			s.open(ctx)
			who := s.known[id].Account
			s.mu.Unlock()
			if who == "" {
				if name, err := s.account(ctx, id); err == nil {
					who = name
					s.note(ctx, id, func(a *about) { a.Account = name })
				}
			}
			return who, m.Path, false
		}
		// WebDAV and S3 served locally, such as OpenList, actually have their content elsewhere
		return strings.ToLower(m.Host), m.Path, m.Kind != "webdav" && m.Kind != "s3" && local(ctx, m.Host)
	}
	return "", "", false
}

// Self tells whether what is mounted at dir is this NAS itself.
func (s *Service) Self(dir string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, m := range all(ctx) {
		if m.Mount == dir {
			return !slices.Contains([]string{"webdav", "s3"}, m.Kind) && whoami[m.Kind].url == "" && local(ctx, m.Host)
		}
	}
	return false
}

// local tells whether host is this machine.
func local(ctx context.Context, host string) bool {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", strings.Trim(host, "[]"))
	mine, _ := net.InterfaceAddrs()
	return err == nil && slices.ContainsFunc(ips, func(ip netip.Addr) bool {
		return ip.IsLoopback() || slices.ContainsFunc(mine, func(a net.Addr) bool {
			p, err := netip.ParsePrefix(a.String())
			return err == nil && p.Addr().Unmap() == ip.Unmap().WithZone("")
		})
	})
}

// account asks the cloud drive who is logged in now.
func (s *Service) account(ctx context.Context, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	kind := ""
	for _, m := range all(ctx) {
		if m.ID == id {
			kind = m.Kind
		}
	}
	ask, ok := whoami[kind]
	if !ok {
		return "", errors.New("Not a cloud drive")
	}
	dir, err := os.MkdirTemp(os.Getenv("XDG_RUNTIME_DIR"), "yesnas-net-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	conf, _, err := s.Configure(ctx, id, dir)
	if err != nil {
		return "", err
	}
	// rclone renews the token when it expires, and writes it back to conf
	if err := exec.CommandContext(ctx, "rclone", "about", "r:", "--config", conf, "--retries", "1").Run(); err != nil {
		return "", errors.New("Can't connect to the cloud drive")
	}
	s.Renew(id, dir)
	text, err := os.ReadFile(conf)
	if err != nil {
		return "", err
	}
	var t struct {
		Access string `json:"access_token"`
	}
	if m := tokenLine.FindStringSubmatch(string(text)); m == nil || json.Unmarshal([]byte(m[1]), &t) != nil {
		return "", errors.New("The sign-in information is invalid. Sign in again.")
	}
	req, err := http.NewRequestWithContext(ctx, ask.method, ask.url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+t.Access)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", errors.New("Can't connect to the cloud drive")
	}
	defer res.Body.Close()
	var out identity
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&out) != nil || out.String() == "" {
		return "", errors.New("The cloud drive didn't return an account")
	}
	return out.String(), nil
}

var whoami = map[string]struct{ method, url string }{
	"onedrive": {http.MethodGet, "https://graph.microsoft.com/v1.0/me/drive?$select=owner"},
	"drive":    {http.MethodGet, "https://www.googleapis.com/drive/v3/about?fields=user(emailAddress,displayName)"},
	"dropbox":  {http.MethodPost, "https://api.dropboxapi.com/2/users/get_current_account"},
}

// identity parses the answers of the three providers together.
type identity struct {
	Owner struct {
		User struct{ Email, DisplayName string }
	}
	User  struct{ EmailAddress, DisplayName string }
	Email string
}

func (i identity) String() string {
	for _, s := range []string{i.Owner.User.Email, i.User.EmailAddress, i.Email, i.Owner.User.DisplayName, i.User.DisplayName} {
		if s != "" {
			return s
		}
	}
	return ""
}
