package netfs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLogin(t *testing.T) {
	const tok = `{"access_token":"a","refresh_token":"r","expiry":"2026-01-01T00:00:00Z"}`
	l, err := readLogin(`{"token":` + tok + `,"drive":"b!x-1","type":"personal"}`)
	if err != nil || l.Drive != "b!x-1" {
		t.Fatal(err, l)
	}
	for _, bad := range []string{"", "x", `{"token":{}}`, `{"token":` + tok + `,"drive":"a\nurl = x"}`} {
		if _, err := readLogin(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	later := strings.Replace(strings.Replace(tok, "2026", "2027", 1), `"a"`, `"b"`, 1)
	if got := newest(l, "[r]\ntoken = "+later+"\n"); string(got.Token) != later {
		t.Error(string(got.Token))
	}
	if got := newest(l, "[r]\ntoken = "+strings.Replace(tok, "2026", "2025", 1)+"\n"); string(got.Token) != tok {
		t.Error("older token won")
	}
	x := saved{Mount: Mount{Kind: "onedrive", Path: "/Photos ü/"}, Key: `{"token":` + tok + `,"drive":"d","type":"personal"}`}
	if err := x.valid(false); err != nil || x.Path != "Photos ü" || x.Key == "" {
		t.Fatal(err, x)
	}
	text, err := x.config(context.Background(), "")
	if err != nil || !strings.Contains(text, "drive_id = d\n") || !strings.Contains(text, "token = "+tok+"\n") {
		t.Error(err, text)
	}
	if between("Paste the following into your remote machine --->\n"+tok+"\n<---End paste") != tok {
		t.Error("token not found")
	}
	var d door
	for _, p := range []string{"", "http://localhost:53682/", "http://localhost:53682/?error=x", "http://localhost:53682/?code=1&state=2"} {
		if _, err := d.enter(context.Background(), p); err == nil {
			t.Error("entered with", p)
		}
	}
}

func TestPatient(t *testing.T) {
	for _, c := range []struct {
		fails []string
		want  string
		tries int
	}{
		{nil, "", 1},
		{[]string{"couldn't list files: serviceNotAvailable: Service unavailable"}, "", 2},
		{[]string{"Incorrect account or password, or no permission", errBusy.Error()}, "", 3},
		{[]string{errBusy.Error(), errBusy.Error(), errBusy.Error()}, errBusy.Error(), 3},
		{[]string{"The name or mount point is the same as a"}, "The name or mount point is the same as a", 1},
	} {
		n, got := 0, ""
		err := patient(t.Context(), time.Millisecond, func() error {
			n++
			if n <= len(c.fails) {
				return errors.New(c.fails[n-1])
			}
			return nil
		})
		if err != nil {
			got = err.Error()
		}
		if got != c.want || n != c.tries {
			t.Errorf("%v: %q after %d tries", c.fails, got, n)
		}
	}
	if err := reason("googleapi: Error 403: Quota exceeded for quota metric 'Queries'"); err != errBusy {
		t.Error(err)
	}
}

func TestRenewed(t *testing.T) {
	conf := func(access, expiry string) string {
		return "[r]\ntype = onedrive\ntoken = {\"access_token\":\"" + access + "\",\"refresh_token\":\"r" + access + "\",\"expiry\":\"" + expiry + "\"}\ndrive_id = D1\ndrive_type = personal\n"
	}
	old := conf("a", "2026-12-01T00:00:00Z")
	if renewed(old, old) != "" || renewed(old, conf("b", "2026-12-02T00:00:00Z")) != "" || renewed(old, "") != "" {
		t.Error("nothing to save")
	}
	l, err := readLogin(renewed(old, conf("b", "2026-12-09T00:00:00Z")))
	if err != nil || l.Drive != "D1" || l.Type != "personal" || !strings.Contains(string(l.Token), "rb") {
		t.Error(l, err)
	}
}
