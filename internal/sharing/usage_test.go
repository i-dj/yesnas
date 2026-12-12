package sharing

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestMeter(t *testing.T) {
	m := newMeter()
	if got := m.add("SMB", map[string]counter{"a": {"x", 100, 5}}); len(got) != 0 {
		t.Error("counted what happened before the start", got)
	}
	// a continues, b is a new connection
	got := m.add("SMB", map[string]counter{"a": {"x", 150, 5}, "b": {"x", 1, 2}})
	if got["x"] != (counter{up: 51, down: 2}) {
		t.Error(got)
	}
	if got := m.add("SMB", map[string]counter{"a": {"x", 10, 0}}); got["x"].up != 10 {
		t.Error("restart of the counter", got)
	}
	now := time.Unix(3600*100+5, 0)
	m.spend("x", counter{up: 1}, now)
	m.spend("x", counter{up: 2, down: 3}, now.Add(time.Minute))
	m.spend("x", counter{}, now.Add(time.Hour))
	if h := m.hours["x"]; len(h) != 1 || h[0] != (hour{100, 3, 3}) {
		t.Error(h)
	}
}

func TestJoin(t *testing.T) {
	u := &shareUsage{}
	u.join("Admin", "10.0.0.2", "SMB")
	u.join("admin", "10.0.0.1", "WebDAV")
	u.join("", "10.0.0.2", "NFS")
	u.join("", "10.0.0.3", "NFS")
	u.join("", "10.0.0.3", "NFS")
	if len(u.People) != 3 || len(u.People[0].IP) != 2 || len(u.People[0].Proto) != 2 {
		t.Error(u.People)
	}
}

func TestTrack(t *testing.T) {
	m := newMeter()
	r := httptest.NewRequest("PUT", "/dav/x/a", strings.NewReader("hello"))
	w, done := m.track(httptest.NewRecorder(), r, "id", "Bob", "10.0.0.1")
	_, _ = io.Copy(io.Discard, r.Body)
	if m.davSeen[davUser{"id", "bob", "10.0.0.1"}].active != 1 {
		t.Error("not online")
	}
	done()
	w, done = m.track(httptest.NewRecorder(), httptest.NewRequest("GET", "/dav/x/a", nil), "id", "Bob", "10.0.0.1")
	http.ServeContent(w, httptest.NewRequest("GET", "/", nil), "a", time.Time{}, strings.NewReader("hey"))
	done()
	if m.dav["id"] != (counter{up: 5, down: 3}) {
		t.Error(m.dav)
	}
}

func TestNFS(t *testing.T) {
	text := "# Version 1.1\n# Path Client Start-time\n#\tStats\n/mnt/Café-1/a\\040b\t10.0.0.0/24\t1765137000\n\tfh_stale: 0\n\tio_read: 12\n\tio_write: 34\n\n"
	if e := parseExports(text); len(e) != 1 || e[0] != (export{"/mnt/Café-1/a b", "10.0.0.0/24", 12, 34}) {
		t.Error(e)
	}
	ip, ok := peer("  1: 03A8A8C0:0801 05A8A8C0:03E7 01 00000000:00000000", nfsPort)
	if !ok || ip != netip.MustParseAddr("192.168.168.5") {
		t.Error(ip, ok)
	}
	if ip, ok = peer("  1: 0000000000000000FFFF000003A8A8C0:0801 0000000000000000FFFF000005A8A8C0:03E7 01 0", nfsPort); !ok || ip != netip.MustParseAddr("192.168.168.5") {
		t.Error(ip, ok)
	}
	if _, ok = peer("  0: 00000000:0801 00000000:0000 0A 0", nfsPort); ok {
		t.Error("listening socket")
	}
	if !allowed([]string{"192.168.168.0/24"}, ip) && !allowed([]string{"192.168.168.5"}, ip) {
		t.Error("allowed")
	}
}
