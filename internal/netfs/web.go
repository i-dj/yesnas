package netfs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
	"yesnas/internal/steady"
	"yesnas/internal/storage"
)

type Recorder interface {
	Record(level events.Level, source, msg string)
}

// Service is the web side: it forwards to the root component and records events.
type Service struct {
	rec   Recorder
	door  door
	prefs Prefs
	since func(ctx context.Context, msg, end string) (int64, error)

	mu    sync.Mutex
	known map[string]about

	placing sync.Mutex // when allocating a mount point
}

// since in NewService finds the first time a sentence appeared in the log.
func NewService(r Recorder, p Prefs, since func(ctx context.Context, msg, end string) (int64, error)) *Service {
	return &Service{rec: r, prefs: p, since: since}
}

func (s *Service) Run(ctx context.Context) error {
	var mu sync.Mutex
	last := map[string]time.Time{}
	// For network storage stuck on read or write, have yesnas-helper reconnect. Several files may be stuck at once; do it only once
	steady.Stuck = func(dir string) {
		mu.Lock()
		again := time.Since(last[dir]) < 2*time.Minute
		if !again {
			last[dir] = time.Now()
		}
		mu.Unlock()
		if again {
			return
		}
		slog.Warn("network storage stuck", "mount", dir)
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		for _, m := range all(ctx) {
			if m.Mount != dir {
				continue
			}
			body, _ := json.Marshal(Request{Mount: m})
			if err := storage.AskHelper(ctx, "net/reset", body, &Reply{}); err != nil {
				slog.Warn("reset network storage", "err", err)
			}
		}
	}
	<-ctx.Done()
	return nil
}

// Online is the network storage currently connected, for the file manager.
func (s *Service) Online(ctx context.Context) []Mount {
	return slices.DeleteFunc(all(ctx), func(m Mount) bool { return m.Status != "on" })
}

// ForBackup is the storage that can hold backups: SMB and NFS must be connected, others upload directly and need not be mounted.
func (s *Service) ForBackup(ctx context.Context) []Mount {
	return slices.DeleteFunc(all(ctx), func(m Mount) bool { return m.Status != "on" && (&saved{Mount: m}).kernel() })
}

func all(ctx context.Context) []Mount {
	var r Reply
	if !storage.HelperReady(ctx) || storage.AskHelper(ctx, "net/list", []byte("{}"), &r) != nil {
		return nil
	}
	return r.Mounts
}

// Renew saves back the login that rclone renewed in dir. A mounted one is renewed by the mount itself, and an unmounted one can only rely on this,
// otherwise OneDrive needs to log in again after 90 days.
func (s *Service) Renew(id, dir string) {
	conf, _ := os.ReadFile(filepath.Join(dir, "rclone.conf"))
	before, _ := os.ReadFile(filepath.Join(dir, "before"))
	key := renewed(string(before), string(conf))
	if key == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list := all(ctx)
	i := slices.IndexFunc(list, func(m Mount) bool { return m.ID == id && m.Status == "off" && (&saved{Mount: m}).cloud() })
	if i < 0 {
		return
	}
	body, err := json.Marshal(Request{Mount: list[i], Key: key})
	if err == nil {
		err = storage.AskHelper(ctx, "net/save", body, &Reply{})
	}
	if err != nil {
		slog.Warn("renew cloud login", "err", err)
	}
}

// renewed is the login information after renewal; if it is newer than the original by less than 7 days, it need not be saved, and it returns empty.
func renewed(before, after string) string {
	a, b := tokenLine.FindStringSubmatch(before), tokenLine.FindStringSubmatch(after)
	if a == nil || b == nil {
		return ""
	}
	var x, y struct{ Expiry time.Time }
	if json.Unmarshal([]byte(a[1]), &x) != nil || json.Unmarshal([]byte(b[1]), &y) != nil || y.Expiry.Sub(x.Expiry) < 7*24*time.Hour {
		return ""
	}
	l := login{Token: json.RawMessage(b[1])}
	for line := range strings.Lines(after) {
		k, v, _ := strings.Cut(strings.TrimSpace(line), " = ")
		switch k {
		case "drive_id":
			l.Drive = v
		case "drive_type":
			l.Type = v
		}
	}
	out, _ := json.Marshal(l)
	if _, err := readLogin(string(out)); err != nil {
		return ""
	}
	return string(out)
}

// Configure writes the rclone config of network storage id in dir, and returns its path and the remote root directory. dir is readable only by itself.
func (s *Service) Configure(ctx context.Context, id, dir string) (conf, root string, err error) {
	if !storage.HelperReady(ctx) {
		return "", "", errors.New("The system helper isn't running or needs an update")
	}
	body, _ := json.Marshal(Request{Mount: Mount{ID: id}})
	var out Reply
	if err = storage.AskHelper(ctx, "net/config", body, &out); err != nil {
		return "", "", err
	}
	conf, key := filepath.Join(dir, "rclone.conf"), filepath.Join(dir, "key")
	if out.Key != "" {
		err = os.WriteFile(key, []byte(out.Key), 0o600)
	}
	if err == nil {
		err = os.WriteFile(conf, []byte(strings.Replace(out.Config, keyMark, key, 1)), 0o600)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "before"), []byte(out.Config), 0o600)
	}
	return conf, out.Root, err
}

func (s *Service) Routes(mux *http.ServeMux) {
	s.speedRoute(mux)
	mux.HandleFunc("GET /api/v1/mounts", func(w http.ResponseWriter, r *http.Request) {
		if !storage.HelperReady(r.Context()) {
			httpx.JSON(w, Reply{Mounts: []Mount{}})
			return
		}
		s.forward(w, r.Context(), "list", Request{}, nil)
	})
	// log in to a cloud drive: login gives the login URL, and code receives the URL after login
	mux.HandleFunc("POST /api/v1/mounts/login", func(w http.ResponseWriter, r *http.Request) {
		s.sign(w, r, "url", func(q signIn) (string, error) {
			if storage.HelperText(r.Context(), "features") != Features {
				return "", errors.New("Connecting cloud drives requires an updated system helper: " + storage.SetupCommand())
			}
			return s.door.open(q.Kind)
		})
	})
	mux.HandleFunc("POST /api/v1/mounts/code", func(w http.ResponseWriter, r *http.Request) {
		s.sign(w, r, "ticket", func(q signIn) (string, error) { return s.door.enter(r.Context(), q.URL) })
	})
	mux.HandleFunc("POST /api/v1/mounts/account", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&q) != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		name, err := s.account(r.Context(), q.ID)
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		s.note(r.Context(), q.ID, func(a *about) { a.Account = name })
		httpx.JSON(w, map[string]string{"account": name})
	})
	mux.HandleFunc("POST /api/v1/mounts/{action}", func(w http.ResponseWriter, r *http.Request) {
		var q Request
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q) != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		action := r.PathValue("action")
		if !slices.Contains([]string{"save", "on", "off", "remove", "test", "dirs", "pubkey"}, action) { // config contains the password
			httpx.Fail(w, http.StatusNotFound, "Unknown action")
			return
		}
		if (&saved{Mount: q.Mount}).cloud() && q.Key != "" {
			var err error
			if q.Key, err = s.door.redeem(q.Key); err != nil {
				httpx.Fail(w, http.StatusConflict, err.Error())
				return
			}
		}
		if action == "save" {
			if err := s.place(r.Context(), &q, q.ID == "" && r.URL.Query().Get("mount") == "0"); err != nil {
				httpx.Fail(w, http.StatusConflict, err.Error())
				return
			}
		}
		word := map[string]string{"save": "Saved network storage %s", "on": "Connected network storage %s", "off": "Disconnected network storage %s", "remove": "Removed network storage %s"}[action]
		var after func(*Reply)
		if action == "save" && q.ID == "" && r.URL.Query().Get("mount") == "0" {
			word, after = "Added backup location %s", s.unmount(q.Mount.Mount)
		}
		name := q.Name
		if name == "" && q.ID != "" { // disconnecting and removing may send only the ID
			_, name, _ = s.Where(q.ID)
		}
		if s.forward(w, context.WithoutCancel(r.Context()), action, q, after) && word != "" {
			s.rec.Record(events.Info, "Storage", fmt.Sprintf(word, name))
		}
	})
}

// unmount disconnects right after saving: the component always mounts once when saving, and storage used only for backup does not need it.
func (s *Service) unmount(dir string) func(*Reply) {
	return func(out *Reply) {
		i := slices.IndexFunc(out.Mounts, func(m Mount) bool { return m.Mount == dir })
		if i < 0 {
			return
		}
		body, _ := json.Marshal(Request{Mount: Mount{ID: out.Mounts[i].ID}})
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for n := 0; ; n++ {
			var now Reply
			err := storage.AskHelper(ctx, "net/off", body, &now)
			if err == nil {
				*out = now
				return
			}
			if n == 4 || ctx.Err() != nil { // it can back up even if left, and is gone after a restart
				slog.Warn("unmount backup place", "err", err)
				return
			}
			time.Sleep(time.Second)
		}
	}
}

// Features are abilities the root component added later; without them only these features are affected, and the rest work as usual.
const Features = "cloud"

type signIn struct{ Kind, URL string }

func (s *Service) sign(w http.ResponseWriter, r *http.Request, name string, do func(signIn) (string, error)) {
	var q signIn
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&q) != nil {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	out, err := do(q)
	if err != nil {
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	httpx.JSON(w, map[string]string{name: out})
}

const lastKey = "net.last"

// place decides the mount point. The name is only a label, and mount points are numbered in order: cloud drives /mnt/cloud1, cloud2 ..., other network storage /mnt/net1 ...,
// and storage used only for backup and not mounted /mnt/backup1 ... Numbers of deleted ones are not reused, so a new one does not take an old path and get mistaken for the old settings; keep the original when modifying.
func (s *Service) place(ctx context.Context, q *Request, backup bool) error {
	list := all(ctx)
	if q.ID != "" {
		i := slices.IndexFunc(list, func(m Mount) bool { return m.ID == q.ID })
		if i < 0 {
			return errors.New("Network storage not found. Refresh and try again.")
		}
		q.Mount.Mount = list[i].Mount
		return nil
	}
	prefix := "/mnt/net"
	switch {
	case backup:
		prefix = "/mnt/backup"
	case (&saved{Mount: q.Mount}).cloud():
		prefix = "/mnt/cloud"
	}
	s.placing.Lock()
	defer s.placing.Unlock()
	last := map[string]int{}
	if err := s.prefs.Load(ctx, lastKey, &last); err != nil {
		return err
	}
	for n := last[prefix] + 1; ; n++ {
		dir := prefix + strconv.Itoa(n)
		if _, err := os.Lstat(dir); err == nil || slices.ContainsFunc(list, func(m Mount) bool { return m.Mount == dir }) {
			continue
		}
		last[prefix], q.Mount.Mount = n, dir
		return s.prefs.Save(ctx, lastKey, last)
	}
}

func (s *Service) forward(w http.ResponseWriter, ctx context.Context, action string, q Request, after func(*Reply)) bool {
	if !storage.HelperReady(ctx) {
		httpx.Fail(w, http.StatusServiceUnavailable, "The system helper isn't running or needs an update: "+storage.SetupCommand())
		return false
	}
	body, err := json.Marshal(q)
	var out Reply
	if err == nil {
		ask := func() error { return storage.AskHelper(ctx, "net/"+action, body, &out) }
		if (&saved{Mount: q.Mount}).cloud() {
			err = patient(ctx, 2*time.Second, ask)
		} else {
			err = ask()
		}
	}
	if err != nil {
		httpx.Fail(w, http.StatusConflict, err.Error())
		return false
	}
	if after != nil {
		after(&out)
	}
	if action == "save" {
		for _, m := range out.Mounts {
			switch {
			case q.ID == "" && m.Mount == q.Mount.Mount:
				s.note(ctx, m.ID, func(a *about) { *a = about{Created: time.Now().UnixMilli()} })
			case q.ID != "" && m.ID == q.ID && q.Key != "": // the account may have changed
				s.note(ctx, m.ID, func(a *about) { a.Account = "" })
			}
		}
	}
	shown := s.show(ctx, out.Mounts)
	for i := range shown {
		shown[i].Error = i18n.T(i18n.Of(w), shown[i].Error) // the reason it cannot connect
	}
	httpx.JSON(w, struct {
		Reply
		Mounts []Shown `json:"mounts"`
	}{out, shown})
	return true
}
