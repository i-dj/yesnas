package files

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A file sent in pieces is whole once the last piece arrives; a piece that doesn't line up is refused.
func TestUploadInPieces(t *testing.T) {
	dir := t.TempDir()
	u := newUploads(nil, &fakeJobs{}, func(context.Context, string) {})
	mux := http.NewServeMux()
	u.routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	call := func(method, path string, body []byte) (int, []byte) {
		req, _ := http.NewRequest(method, srv.URL+upBase+path, bytes.NewReader(body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(res.Body)
		return res.StatusCode, b.Bytes()
	}
	data := bytes.Repeat([]byte("abcdefghij"), 1000)
	_, b := call("POST", "", []byte(fmt.Sprintf(`{"dir":%q,"files":[{"name":"p.bin","size":%d,"modified":1}]}`, dir, len(data))))
	var o opened
	_ = json.Unmarshal(b, &o)
	if code, _ := call("PUT", "/"+o.ID+"/0?offset=0&end=20000", data); code != 400 {
		t.Error("a piece past the end was accepted", code)
	}
	for at := 0; at < len(data); at += 3000 {
		end := min(at+3000, len(data))
		code, b := call("PUT", fmt.Sprintf("/%s/0?offset=%d&end=%d", o.ID, at, end), data[at:end])
		if code != 204 || len(b) != 0 {
			t.Fatal(at, code, string(b))
		}
		if end < len(data) {
			var s slot
			_, got := call("GET", fmt.Sprintf("/%s/0?peek=1", o.ID), nil)
			_ = json.Unmarshal(got, &s)
			if s.Offset != int64(end) || s.Done {
				t.Fatal(at, string(got))
			}
			if _, err := os.Stat(filepath.Join(dir, "p.bin")); err == nil {
				t.Fatal("placed before the last piece")
			}
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "p.bin")); !bytes.Equal(got, data) {
		t.Error("content differs", len(got))
	}
}
