package httpx

import (
	"compress/gzip"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestBig(t *testing.T) {
	for _, accept := range []string{"", "gzip, br"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", accept)
		w := httptest.NewRecorder()
		Big(w, r, []int{1, 2, 3})
		if zipped := w.Header().Get("Content-Encoding") == "gzip"; zipped != (accept != "") {
			t.Fatalf("accept %q: zipped = %v", accept, zipped)
		}
		dec := json.NewDecoder(w.Body)
		if accept != "" {
			zr, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			dec = json.NewDecoder(zr)
		}
		var got []int
		if err := dec.Decode(&got); err != nil || len(got) != 3 {
			t.Fatalf("accept %q: got %v, %v", accept, got, err)
		}
	}
}
