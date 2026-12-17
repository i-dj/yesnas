package webapps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"yesnas/internal/auth"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

// An app's own settings are part of YesNAS's settings pages. The pages call the app through YesNAS, which adds the app's
// import token and the name of the signed-in user; the app still checks itself what that user may change.

const uuidPart = `[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}`

type call struct {
	methods string
	path    *regexp.Regexp
	member  bool // everyone's own; the rest is for admins
}

// moving is the address that starts and ends moving a photo folder
var moving = regexp.MustCompile(`^sources/(` + uuidPart + `)/move$`)

// calls are the only requests passed on. The app's addresses have no other characters, so nothing needs escaping.
var calls = []call{
	{"GET POST", regexp.MustCompile(`^sources$`), true},
	{"PATCH DELETE", regexp.MustCompile(`^sources/` + uuidPart + `$`), true},
	{"POST", regexp.MustCompile(`^sources/` + uuidPart + `/scan$`), true},
	{"POST DELETE", moving, true},
	{"GET", regexp.MustCompile(`^settings$`), false},
	{"PUT DELETE", regexp.MustCompile(`^settings/[a-z0-9_]+(\.[a-z0-9_]+)*$`), false},
	{"GET PUT", regexp.MustCompile(`^perf$`), false},
}

const maxReply = 4 << 20

// appError is a reply of an app that isn't a success
type appError struct {
	code int
	msg  string // the app's reason, in its own words; empty when it gave none
}

func (e appError) Error() string { return http.StatusText(e.code) + " " + e.msg }

// ask sends one request to an app for a user and returns the JSON it replied with, nil when there is none.
func ask(ctx context.Context, app App, user, method, path string, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, app.Upstream+"/api/"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if len(body) > 0 {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("X-Import-Token", app.ImportToken)
	r.Header.Set("X-On-Behalf-Of", user)
	res, err := appClient.Do(r)
	if err != nil {
		return nil, errors.Join(errDown, err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return nil, errors.Join(errDown, err)
	}
	if res.StatusCode/100 != 2 {
		var e struct{ Error string }
		_ = json.Unmarshal(out, &e)
		return nil, appError{res.StatusCode, e.Error}
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, nil
	}
	if !json.Valid(out) {
		return nil, appError{http.StatusNotFound, ""} // a web page: the app doesn't know this address
	}
	return out, nil
}

// app finds an app by its ID.
func (s *Service) app(id string) (App, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.apps, func(a App) bool { return a.ID == id })
	if i < 0 {
		return App{}, false
	}
	return s.apps[i], true
}

// manage passes a request of a settings page on to the app.
func (s *Service) manage(w http.ResponseWriter, r *http.Request) {
	s.pass(w, r, auth.Name(r.Context()), auth.IsAdmin(r.Context()))
}

func (s *Service) pass(w http.ResponseWriter, r *http.Request, user string, admin bool) {
	path := r.PathValue("path")
	i := slices.IndexFunc(calls, func(c call) bool {
		return slices.Contains(strings.Fields(c.methods), r.Method) && c.path.MatchString(path)
	})
	if i < 0 || strings.HasPrefix(path, "settings/net.") { // the network is YesNAS's own
		http.NotFound(w, r)
		return
	}
	if user == "" || !calls[i].member && !admin {
		httpx.Fail(w, http.StatusForbidden, "Only admins can do this")
		return
	}
	app, ok := s.app(r.PathValue("id"))
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "This app isn't set up")
		return
	}
	if app.ImportToken == "" {
		httpx.Fail(w, http.StatusConflict, "This app's import token isn't set")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || len(body) > 0 && !json.Valid(body) {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	out, err := ask(r.Context(), app, user, r.Method, path, body)
	if err != nil {
		refuse(w, err)
		return
	}
	if r.Method == http.MethodPost && moving.MatchString(path) || r.Method == http.MethodPatch || path == "sources" {
		s.followMoves(app, user, out)
	}
	w.Header().Set("Cache-Control", "no-store")
	if out == nil {
		out = []byte("{}")
	}
	httpx.JSON(w, inWords(i18n.Of(w), out))
}

// refuse tells the web page why the app didn't do it. A 401 is never passed on: it would mean the YesNAS session ended.
func refuse(w http.ResponseWriter, err error) {
	var e appError
	switch {
	case !errors.As(err, &e):
		slog.Warn("app settings", "err", err)
		httpx.Fail(w, http.StatusBadGateway, "This app isn't running")
	case e.code == http.StatusUnauthorized:
		httpx.Fail(w, http.StatusConflict, "The app doesn't know this account. Open the app once, then try again")
	case e.code/100 == 4 && e.msg != "":
		msg := i18n.Back(e.msg)
		if i18n.HasHan(msg) && i18n.Of(w) != i18n.Zh {
			msg = "The app couldn't do this"
		}
		httpx.Fail(w, e.code, msg)
	case e.code/100 == 3 || e.code == http.StatusNotFound || e.code == http.StatusMethodNotAllowed:
		httpx.Fail(w, http.StatusConflict, "Update the app to change its settings here")
	default:
		slog.Warn("app settings", "status", e.code, "err", e.msg)
		httpx.Fail(w, http.StatusBadGateway, "The app keeps reporting a problem. Try again later")
	}
}

// inWords puts the sentences for people in an app's reply into the language of the page; everything else stays as it is.
func inWords(lang string, reply []byte) any {
	d := json.NewDecoder(bytes.NewReader(reply))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return json.RawMessage(reply)
	}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			for k, x := range v {
				if msg, ok := x.(string); ok && (k == "error" || k == "last_error" || k == "ai_paused") {
					v[k] = i18n.T(lang, i18n.Back(msg))
				} else {
					walk(x)
				}
			}
		}
	}
	walk(v)
	return v
}
