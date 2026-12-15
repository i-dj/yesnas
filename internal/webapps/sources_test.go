package webapps

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yesnas/internal/files"
)

func TestCheckSource(t *testing.T) {
	type who struct{}
	s := &Service{
		ActAs: func(ctx context.Context, name string) (context.Context, bool, error) {
			if name == "broken" {
				return ctx, false, errors.New("no database")
			}
			return context.WithValue(ctx, who{}, name), name == "ann", nil
		},
		Access: func(ctx context.Context, path string) (files.Access, error) {
			if ctx.Value(who{}) != "ann" {
				t.Error("asked for", ctx.Value(who{}))
			}
			switch path {
			case "/gone":
				return files.Access{}, files.ErrNoFolder
			case "rel":
				return files.Access{}, files.ErrPath
			}
			return files.Access{Read: true, Path: "/real", Skip: []string{}}, nil
		},
	}
	s.set([]App{{ID: "photos", Upstream: "http://127.0.0.1:1", ImportToken: token}, {ID: "plain", Upstream: "http://127.0.0.1:1"}})
	mux := http.NewServeMux()
	s.Routes(mux)
	for _, c := range []struct {
		name, app, token, user, from, proxy, body string
		want                                      int
	}{
		{"fine", "photos", token, "ann", "127.0.0.1:9", "", `{"path":"/x"}`, 200},
		{"fine on IPv6", "photos", token, "ann", "[::1]:9", "", `{"path":"/x"}`, 200},
		{"wrong token", "photos", token + "x", "ann", "127.0.0.1:9", "", `{"path":"/x"}`, 401},
		{"no token sent", "photos", "", "ann", "127.0.0.1:9", "", `{"path":"/x"}`, 401},
		{"no token set", "plain", "", "ann", "127.0.0.1:9", "", `{"path":"/x"}`, 401},
		{"no such app", "nope", token, "ann", "127.0.0.1:9", "", `{"path":"/x"}`, 401},
		{"unknown user", "photos", token, "bob", "127.0.0.1:9", "", `{"path":"/x"}`, 401},
		{"no user", "photos", token, "", "127.0.0.1:9", "", `{"path":"/x"}`, 401},
		{"other device", "photos", token, "ann", "192.168.1.9:9", "", `{"path":"/x"}`, 401},
		{"through a proxy", "photos", token, "ann", "127.0.0.1:9", "127.0.0.1", `{"path":"/x"}`, 401},
		{"database down", "photos", token, "broken", "127.0.0.1:9", "", `{"path":"/x"}`, 500},
		{"bad body", "photos", token, "ann", "127.0.0.1:9", "", `nonsense`, 400},
		{"relative", "photos", token, "ann", "127.0.0.1:9", "", `{"path":"rel"}`, 400},
		{"gone", "photos", token, "ann", "127.0.0.1:9", "", `{"path":"/gone"}`, 404},
	} {
		r := httptest.NewRequest("POST", "/api/v1/webapps/"+c.app+"/sources/check", strings.NewReader(c.body))
		r.RemoteAddr = c.from
		r.Header.Set("X-Import-Token", c.token)
		r.Header.Set("X-On-Behalf-Of", c.user)
		if c.proxy != "" {
			r.Header.Set("X-Forwarded-For", c.proxy)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != c.want || strings.Contains(w.Body.String(), token) {
			t.Error(c.name, w.Code, w.Body)
		}
		if c.want == 200 && strings.TrimSpace(w.Body.String()) != `{"read":true,"write":false,"path":"/real","skip":[]}` {
			t.Error(c.name, w.Body)
		}
	}
}
