package search

import (
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
)

func TestModels(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer x" {
			t.Error("token")
		}
		got = append(got, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	s := &Service{ai: prefs{Model: "chinese-clip-vit-l-14", Token: "x", Port: uint16(n)}}
	mux := http.NewServeMux()
	s.Routes(mux)
	for _, c := range []struct {
		method, id string
		want       int
	}{
		{"POST", "antelopev2", 200},
		{"DELETE", "buffalo_l", 200},
		{"DELETE", "antelopev2", 200}, // only apps use it
		{"DELETE", "chinese-clip-vit-l-14", 409},
		{"POST", "else", 400},
		{"DELETE", "..%2Fconfig", 400},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(c.method, base+"/ai/models/"+c.id, nil))
		if w.Code != c.want {
			t.Error(c.method, c.id, w.Code, w.Body)
		}
	}
	if want := []string{"POST /models/antelopev2/download", "DELETE /models/buffalo_l", "DELETE /models/antelopev2"}; !slices.Equal(got, want) {
		t.Error(got)
	}
	for _, m := range catalog {
		if m.Kind == "clip" && !slices.ContainsFunc(catalog, func(f model) bool { return f.ID == faces[m.ID] && f.Kind == "face" }) {
			t.Error("no face model for", m.ID)
		}
	}
	if searchModel("antelopev2") || !searchModel("chinese-clip-vit-b-16") {
		t.Error("only search models can be chosen")
	}
}
