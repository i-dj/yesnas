package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	h := Guard(func(h string) bool { return h == "nas.example.com" }, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		method, host, origin string
		want                 int
	}{
		{"GET", "192.168.1.2:8088", "", 200},
		{"GET", "[fe80::1]:8088", "", 200},
		{"GET", "yesnas.local:8088", "", 200},
		{"GET", "localhost", "", 200},
		{"GET", "nas.example.com", "", 200},
		{"GET", "evil.com:8088", "", 421},
		{"POST", "192.168.1.2:8088", "http://192.168.1.2:8088", 200},
		{"POST", "192.168.1.2:8088", "http://evil.com", 403},
	} {
		r := httptest.NewRequest(c.method, "/", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%+v: got %d", c, w.Code)
		}
	}
}
