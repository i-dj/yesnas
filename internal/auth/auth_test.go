package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"crypto/sha256"
)

func TestRequire(t *testing.T) {
	s := New(nil, nil, nil)
	s.cache[sha256.Sum256([]byte("good"))] = session{name: "me", role: Admin, perm: Perm{Remote: true}, expires: time.Now().Add(time.Hour), checked: time.Now()}
	s.cache[sha256.Sum256([]byte("old"))] = session{name: "me", role: Admin, perm: Perm{Remote: true}, expires: time.Now().Add(-time.Hour), checked: time.Now()}
	h := s.Require(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		path, token string
		want        int
	}{
		{"/", "", 200},
		{"/api/v1/auth", "", 200},
		{"/api/v1/auth/login", "", 200},
		{"/api/v1/authx", "", 401},
		{"/api/v1/containers", "", 401},
		{"/api/v1/containers", "old", 401},
		{"/api/v1/containers", "good", 200},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		if c.token != "" {
			r.AddCookie(&http.Cookie{Name: cookie, Value: c.token})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%+v: got %d", c, w.Code)
		}
	}
}
