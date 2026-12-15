package webapps

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"yesnas/internal/files"
	"yesnas/internal/i18n"
)

const token = "test-token"

// fakeApp takes resumable uploads like a photo app
type fakeApp struct {
	mu      sync.Mutex
	ups     map[string]*upload
	have    map[string]bool // contents in the library
	creates int
	user    string
	album   string
	cut     bool // drop the connection once, halfway through a file
	lose    bool // take the file in once but lose the reply
	status  int  // reply this to everything
}

type upload struct {
	name string
	size int64
	got  []byte
	dup  string
}

func (a *fakeApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.status != 0 {
		w.WriteHeader(a.status)
		return
	}
	if r.Header.Get("X-Import-Token") != token || r.Header.Get("Tus-Resumable") != "1.0.0" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	a.user = r.Header.Get("X-On-Behalf-Of")
	id := strings.TrimPrefix(r.URL.Path, uploadsPath)
	u := a.ups[id]
	switch r.Method {
	case http.MethodPost:
		meta := map[string]string{}
		for _, kv := range strings.Split(r.Header.Get("Upload-Metadata"), ",") {
			k, v, _ := strings.Cut(kv, " ")
			b, _ := base64.StdEncoding.DecodeString(v)
			meta[k] = string(b)
		}
		a.album = meta["album"]
		if strings.HasSuffix(meta["filename"], ".webm") {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		a.creates++
		id = strconv.Itoa(a.creates)
		size, _ := strconv.ParseInt(r.Header.Get("Upload-Length"), 10, 64)
		a.ups[id] = &upload{name: meta["filename"], size: size}
		w.Header().Set("Location", "http://elsewhere.example/api/uploads/"+id) // must not be followed
		w.WriteHeader(http.StatusCreated)
	case http.MethodHead:
		if u == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Upload-Offset", strconv.Itoa(len(u.got)))
		if u.dup != "" {
			w.Header().Set(duplicateHeader, u.dup)
		}
	case http.MethodPatch:
		if r.Header.Get("Upload-Offset") != strconv.Itoa(len(u.got)) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if a.cut && u.size > 4 {
			a.cut = false
			half, _ := io.ReadAll(io.LimitReader(r.Body, u.size/2))
			u.got = append(u.got, half...)
			panic(http.ErrAbortHandler)
		}
		rest, _ := io.ReadAll(r.Body)
		u.got = append(u.got, rest...)
		u.dup = strconv.FormatBool(a.have[string(u.got)])
		a.have[string(u.got)] = true
		if a.lose {
			a.lose = false
			panic(http.ErrAbortHandler)
		}
		w.Header().Set(duplicateHeader, u.dup)
		w.Header().Set("Upload-Offset", strconv.Itoa(len(u.got)))
		w.WriteHeader(http.StatusNoContent)
	}
}

// fakeFolder lists names in order; a name with no content can't be opened
type fakeFolder struct {
	dir   string
	names []string
}

func (f fakeFolder) Walk(_ context.Context, each func(string, int64)) (int, error) {
	for _, n := range f.names {
		size := int64(1)
		if st, err := os.Stat(filepath.Join(f.dir, n)); err == nil {
			size = st.Size()
		}
		each(n, size)
	}
	return 0, nil
}

func (f fakeFolder) Open(name string) (*os.File, os.FileInfo, error) {
	file, err := os.Open(filepath.Join(f.dir, name))
	if err != nil {
		return nil, nil, err
	}
	st, err := file.Stat()
	return file, st, err
}

func folderOf(t *testing.T, all ...string) fakeFolder {
	f := fakeFolder{dir: t.TempDir()}
	for _, x := range all {
		name, text, ok := strings.Cut(x, "=")
		f.names = append(f.names, name)
		if ok {
			if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return f
}

func run(t *testing.T, a *fakeApp, f folder) (summary string, err error) {
	t.Helper()
	if a.ups == nil {
		a.ups, a.have = map[string]*upload{}, map[string]bool{}
	}
	old := retries
	retries = []time.Duration{time.Millisecond, time.Millisecond}
	defer func() { retries = old }()
	srv := httptest.NewServer(a)
	srv.Config.ErrorLog = nil
	defer srv.Close()
	s := &Service{turn: make(chan struct{}, 1)}
	err = s.copyIn(context.Background(), sender{srv.URL, token, "ann", "an-album"}, f, func(_ float64, d string) { summary = d })
	return summary, err
}

func TestImport(t *testing.T) {
	a := &fakeApp{}
	f := folderOf(t, "Ünï 1.JPG=one", "2.jpg=two", "copy.jpg=one", "notes.txt=hi", "v.webm=video", "empty.jpg=")
	got, err := run(t, a, f)
	if err != nil || got != "2 imported, 1 already in the library, 3 skipped" {
		t.Fatal(got, err)
	}
	if a.user != "ann" || a.album != "an-album" || a.ups["1"].name != "Ünï 1.JPG" {
		t.Error(a.user, a.album, a.ups["1"].name)
	}
	// importing again adds nothing
	if got, err := run(t, a, f); err != nil || got != "0 imported, 3 already in the library, 3 skipped" {
		t.Error(got, err)
	}
}

func TestImportGoesOnAfterBrokenConnection(t *testing.T) {
	a := &fakeApp{cut: true}
	got, err := run(t, a, folderOf(t, "a.mov=0123456789"))
	if err != nil || got != "1 imported" || a.creates != 1 || string(a.ups["1"].got) != "0123456789" {
		t.Fatal(got, err, a.creates)
	}
	// the reply was lost, but the app has the file: it isn't sent twice, nor counted as one it already had
	a = &fakeApp{lose: true}
	if got, err := run(t, a, folderOf(t, "a.mov=0123456789")); err != nil || got != "1 imported" || a.creates != 1 {
		t.Fatal(got, err, a.creates)
	}
}

func TestImportFailures(t *testing.T) {
	four := folderOf(t, "1.jpg=1", "2.jpg=2", "3.jpg=3", "4.jpg=4", "5.jpg=5")
	for status, want := range map[int]error{401: errRefused, 403: errRefused, 507: errFull, 500: errTrouble} {
		if _, err := run(t, &fakeApp{status: status}, four); !errors.Is(err, want) {
			t.Error(status, err)
		}
	}
	got, err := run(t, &fakeApp{}, folderOf(t, "1.jpg=1", "gone.jpg"))
	if !errors.Is(err, errPart) || got != "1 imported, 1 failed" || err.Error() != "1 imported, 1 failed. Import the folder again to retry the rest" {
		t.Error("unreadable file", got, err)
	}
	if zh := i18n.T(i18n.Zh, err.Error()); strings.Contains(zh, "import") || strings.Contains(zh, "failed") {
		t.Error("not translated", zh)
	}
	if _, err := run(t, &fakeApp{}, folderOf(t, "a.txt=1")); err == nil {
		t.Error("a folder without photos")
	}
	// nothing listens there
	old := retries
	retries = nil
	defer func() { retries = old }()
	s := &Service{turn: make(chan struct{}, 1)}
	if err := s.copyIn(context.Background(), sender{"http://127.0.0.1:1", token, "ann", ""}, four, func(float64, string) {}); !errors.Is(err, errDown) {
		t.Error("app down", err)
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.copyIn(stopped, sender{"http://127.0.0.1:1", token, "ann", ""}, four, func(float64, string) {}); !errors.Is(err, errStopped) {
		t.Error("stopped", err)
	}
}

func TestStalledApp(t *testing.T) {
	old, oldStall := retries, stall
	retries, stall = nil, 50*time.Millisecond
	defer func() { retries, stall = old, oldStall }()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("Location", "/api/uploads/x")
			w.WriteHeader(http.StatusCreated)
			return
		}
		<-release // never reads
	}))
	defer srv.Close()
	defer close(release)
	big := bytes.NewReader(make([]byte, 64<<20))
	start := time.Now()
	_, err := sender{srv.URL, token, "ann", ""}.send(context.Background(), file{"a.mov", big.Size(), start, big}, func(int64) {})
	if err == nil || time.Since(start) > 10*time.Second {
		t.Fatal(err, time.Since(start))
	}
}

func TestTokenStaysHere(t *testing.T) {
	s := &Service{}
	s.set([]App{{ID: "photos", Name: "Photos", Upstream: "http://127.0.0.1:1", ImportToken: token}, {ID: "other", Name: "Other", Upstream: "http://127.0.0.1:1"}})
	w := httptest.NewRecorder()
	s.list(w, httptest.NewRequest("GET", "/api/v1/webapps", nil))
	var got []App
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || strings.Contains(w.Body.String(), token) || !got[0].CanImport || got[1].CanImport {
		t.Fatal(w.Body.String(), err)
	}
	if s.apps[0].ImportToken != token {
		t.Error("the list changed the stored app")
	}
}

// a browser can't say it acts for someone else
func TestProxyDropsOnBehalf(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-On-Behalf-Of") + r.Header.Get("X-Import-Token")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	r := httptest.NewRequest("GET", "/apps/photos/", nil)
	r.Header.Set("X-On-Behalf-Of", "admin")
	r.Header.Set("X-Import-Token", "guess")
	newProxy("photos", u).ServeHTTP(httptest.NewRecorder(), r)
	if got != "" {
		t.Fatal(got)
	}
}

type noJobs struct{}

func (noJobs) BeginReport(string, string, string) (int64, func(float64, string), func(error)) {
	panic("started")
}

func TestImportRefuses(t *testing.T) {
	denied := fmt.Errorf("no")
	s := &Service{ctx: context.Background(), Jobs: noJobs{}, running: map[string]bool{}, Open: func(context.Context, string) (*files.Folder, error) { return nil, denied }}
	s.set([]App{{ID: "photos", Upstream: "http://127.0.0.1:1", ImportToken: token}, {ID: "plain", Upstream: "http://127.0.0.1:1"}})
	mux := http.NewServeMux()
	s.Routes(mux)
	for _, c := range []struct {
		id, body string
		want     int
	}{
		{"nope", `{"path":"/x"}`, 404},
		{"plain", `{"path":"/x"}`, 409},
		{"photos", `{"path":"/x"}`, 409}, // nobody signed in
		{"photos", `{"path":"/x","album":"../x"}`, 400},
		{"photos", `nonsense`, 400},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/webapps/"+c.id+"/import", strings.NewReader(c.body)))
		if w.Code != c.want {
			t.Error(c.id, c.body, w.Code)
		}
	}
}
