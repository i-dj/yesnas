package security

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/storage"
)

// Handling after the user says "not me": stop the damage first; everything can be undone.

func (s *Service) refuseRoutes(mux *http.ServeMux) {
	do := func(work func(ctx context.Context, r *http.Request, id string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
			defer cancel()
			s.acting.Lock() // one at a time, so a double click does not run it twice
			err := work(ctx, r, r.PathValue("id"))
			s.acting.Unlock()
			if err != nil {
				httpx.Fail(w, http.StatusConflict, err.Error())
				return
			}
			httpx.JSON(w, s.viewFor(r))
		}
	}
	mux.HandleFunc("POST /api/v1/security/alerts/{id}/refuse", do(s.refuse))
	mux.HandleFunc("POST /api/v1/security/alerts/{id}/undo", do(func(ctx context.Context, _ *http.Request, id string) error { return s.undo(ctx, id) }))
	mux.HandleFunc("POST /api/v1/security/alerts/{id}/end", do(func(ctx context.Context, _ *http.Request, id string) error { return s.end(ctx, id) }))
	mux.HandleFunc("GET /api/v1/security/alerts/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		a, want, ok := s.alert(r.PathValue("id"))
		text := ""
		if ok && a.Kind == "file" && want != "" {
			text, _ = ask(r.Context(), "file-diff", map[string]any{"value": a.Key, "root": want})
		}
		httpx.JSON(w, map[string]string{"text": text})
	})
	mux.HandleFunc("DELETE /api/v1/security/ports/{port}", func(w http.ResponseWriter, r *http.Request) {
		if err := s.unshut(context.WithoutCancel(r.Context()), atoi(r.PathValue("port"))); err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, s.viewFor(r))
	})
}

// ask has the system management component do something and returns the text it gives back.
func ask(ctx context.Context, action string, body map[string]any) (string, error) {
	b, _ := json.Marshal(body)
	var out struct{ Text string }
	err := storage.AskHelper(ctx, "system/"+action, b, &out)
	if err != nil && err.Error() == "Unknown action" {
		err = errors.New("The system helper needs an update: " + storage.SetupCommand())
	}
	return out.Text, err
}

// alert finds one alert; want is the approved state of the key file, empty if there was none then.
func (s *Service) alert(id string) (a Alert, want string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.st.Alerts, func(x Alert) bool { return x.ID == id })
	if i < 0 {
		return a, "", false
	}
	a = s.st.Alerts[i]
	if s.st.Base != nil {
		want = s.st.Base.Files[a.Key]
	}
	return a, want, true
}

// put changes one alert; nil removes it.
func (s *Service) put(ctx context.Context, id string, set func(a *Alert)) {
	s.mu.Lock()
	if i := slices.IndexFunc(s.st.Alerts, func(x Alert) bool { return x.ID == id }); i >= 0 {
		if set == nil {
			s.st.Alerts = slices.Delete(slices.Clone(s.st.Alerts), i, i+1)
		} else {
			s.st.Alerts = slices.Clone(s.st.Alerts)
			set(&s.st.Alerts[i])
		}
	}
	s.mu.Unlock()
	s.save(ctx)
}

var errGone = errors.New("This alert has already been handled")

func (s *Service) refuse(ctx context.Context, r *http.Request, id string) error {
	a, want, ok := s.alert(id)
	if !ok || a.Done > 0 {
		return errGone
	}
	undo := ""
	var err error
	switch a.Kind {
	case "file":
		undo, err = ask(ctx, "file-undo", map[string]any{"value": a.Key, "root": want})
	case "account":
		_, err = ask(ctx, "account-off", map[string]any{"value": a.Key, "on": true})
	case "port":
		err = s.shutPort(ctx, a.port())
	case "proc":
		a.PIDs, err = s.pause(ctx, a.Key, nil)
	case "login":
		err = s.refuseLogin(ctx, r, a)
	default:
		err = errGone
	}
	if err != nil {
		return err
	}
	s.put(ctx, id, func(x *Alert) { x.Done, x.Undo, x.PIDs = time.Now().UnixMilli(), undo, a.PIDs })
	s.rec.Record(events.Warn, source, "Handled as not yours: "+a.name())
	return nil
}

// undo reverts the handling above; the alert goes back to the unhandled state.
func (s *Service) undo(ctx context.Context, id string) error {
	a, _, ok := s.alert(id)
	if !ok || a.Done == 0 {
		return errGone
	}
	var err error
	switch a.Kind {
	case "file":
		_, err = ask(ctx, "file-redo", map[string]any{"value": a.Key, "root": a.Undo})
	case "account":
		_, err = ask(ctx, "account-off", map[string]any{"value": a.Key, "on": false})
	case "port":
		return s.unshut(ctx, a.port())
	case "proc":
		_, exe, _ := strings.Cut(a.Key, ":")
		for _, pid := range a.PIDs {
			// ones that already ended need no handling
			if _, e := ask(ctx, "isolate", map[string]any{"pid": pid, "value": exe, "on": false}); e != nil && running(pid) {
				err = e
			}
		}
	case "login":
		if err = firewall(ctx, "unban", a.ip(), 0); err == nil {
			s.mu.Lock()
			s.st.Bans = slices.DeleteFunc(slices.Clone(s.st.Bans), func(b Ban) bool { return b.IP == a.ip() })
			s.mu.Unlock()
		}
	}
	if err != nil {
		return err
	}
	s.put(ctx, id, func(x *Alert) { x.Done, x.Undo, x.PIDs = 0, "", nil })
	s.rec.Record(events.Info, source, "Undid the response to: "+a.name())
	return nil
}

// end ends the suspicious programs that were paused.
func (s *Service) end(ctx context.Context, id string) error {
	a, _, ok := s.alert(id)
	if !ok || a.Done == 0 || a.Kind != "proc" {
		return errGone
	}
	_, exe, _ := strings.Cut(a.Key, ":")
	for _, pid := range a.PIDs {
		if _, err := ask(ctx, "proc-end", map[string]any{"pid": pid, "value": exe}); err != nil && running(pid) {
			return err
		}
	}
	s.put(ctx, id, nil) // alerts again when it runs again
	s.rec.Record(events.Warn, source, "Ended the program: "+a.name())
	return nil
}

func running(pid int) bool { _, err := os.Stat("/proc/" + itoa(pid)); return err == nil }

// pause pauses the suspicious programs that are running; those in had are already stopped. None running is not an error: if it runs later it is stopped immediately.
func (s *Service) pause(ctx context.Context, key string, had []int) ([]int, error) {
	x, err := scan(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(had)
	for _, p := range x.Procs {
		if procKey(p) != key || slices.Contains(had, p.PID) {
			continue
		}
		if _, err := ask(ctx, "isolate", map[string]any{"pid": p.PID, "value": p.Exe, "on": true}); err != nil {
			if running(p.PID) {
				return out, err
			}
			continue
		}
		out = append(out, p.PID)
	}
	return out, nil
}

func (s *Service) refuseLogin(ctx context.Context, r *http.Request, a Alert) error {
	ip := a.ip()
	if !public(ip) {
		return errors.New("Invalid IP address")
	}
	if visitor(r) == ip {
		return errors.New("You're using this address right now. Blocking it would cut you off")
	}
	if err := s.ban(ctx, ip, "Sign-in wasn't you", 0); err != nil {
		return err
	}
	name, _, _ := strings.Cut(a.Key, "@")
	if s.SignOut != nil {
		return s.SignOut(ctx, name, r)
	}
	return nil
}

/* -- blocked ports -- */

func (s *Service) setShut(ctx context.Context, ports []int) error {
	if ports == nil {
		ports = []int{}
	}
	if _, err := ask(ctx, "port-shut", map[string]any{"ports": ports}); err != nil {
		return err
	}
	s.mu.Lock()
	s.st.Shut = ports
	s.mu.Unlock()
	return nil
}

func (s *Service) shutPort(ctx context.Context, port int) error {
	if port == sshPort() || s.Needed != nil && slices.Contains(s.Needed(), port) {
		return errors.New("The admin page and SSH need this port, so it can't be blocked")
	}
	s.mu.Lock()
	ports := slices.Clone(s.st.Shut)
	s.mu.Unlock()
	if !slices.Contains(ports, port) {
		ports = append(ports, port)
	}
	return s.setShut(ctx, ports)
}

// unshut stops blocking port; its alert also goes back to the unhandled state.
func (s *Service) unshut(ctx context.Context, port int) error {
	s.mu.Lock()
	ports := slices.DeleteFunc(slices.Clone(s.st.Shut), func(p int) bool { return p == port })
	s.mu.Unlock()
	if err := s.setShut(ctx, ports); err != nil {
		return err
	}
	s.mu.Lock()
	s.st.Alerts = slices.Clone(s.st.Alerts)
	for i := range s.st.Alerts {
		if a := &s.st.Alerts[i]; a.Kind == "port" && a.port() == port {
			a.Done = 0
		}
	}
	s.mu.Unlock()
	s.save(ctx)
	s.rec.Record(events.Info, source, "Unblocked port "+itoa(port))
	return nil
}
