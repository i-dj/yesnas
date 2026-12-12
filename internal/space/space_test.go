package space

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScan(t *testing.T) {
	root := t.TempDir()
	put := func(name string, b byte, n int) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, bytes.Repeat([]byte{b}, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const m = 2 << 20
	put("Photos/2026/a.jpg", 1, m)
	put("Photos/2026/b.jpg", 1, m)
	put("Photos/c.jpg", 2, m)        // same size, different content
	put("Photos/.cache/d.jpg", 1, m) // hidden
	put("Backup/.yesnas-backup", 1, 1)
	put("Backup/a.jpg", 1, m)   // an extra copy in the backup is intentional
	put("app/data/a.jpg", 1, m) // the container's own
	// snapshots are readable only by root; do not treat that as not fully seen
	if err := os.Mkdir(filepath.Join(root, ".snapshots"), 0); err != nil {
		t.Fatal(err)
	}
	x := scan(context.Background(), root, time.Now(), []string{filepath.Join(root, "app/data")})
	if x.partial || x.kinds["image"] < 6*m {
		t.Fatalf("kinds %v partial %v", x.kinds, x.partial)
	}
	d := x.dupes(context.Background())
	if len(d) != 1 || len(d[0].Paths) != 2 || filepath.Base(d[0].Paths[1]) != "b.jpg" {
		t.Fatalf("dupes %+v", d)
	}
	if got := mainly(x.born[7]["image"]); got != filepath.Join(root, "Photos") {
		t.Fatalf("mainly %q", got)
	}
}

func TestGrow(t *testing.T) {
	const gb = int64(1e9)
	now := map[string]Sample{
		"/":    {Used: 100 * gb, Free: 10 * gb, Kinds: map[string]int64{"docker": 60 * gb, "system": 40 * gb}},
		"/new": {Used: 500 * gb, Free: gb, Kinds: map[string]int64{"video": 500 * gb}},
	}
	old := map[string]Sample{"/": {Used: 95 * gb, Kinds: map[string]int64{"docker": 50 * gb, "system": 41 * gb, "trash": 4 * gb}}}
	g := grow(7, now, old, map[string]string{"/": "System drive"}, nil)
	if !g.Exact || g.Total != 5*gb || g.Left != 14 || g.Full != "System drive" || len(g.Sources) != 1 || g.Sources[0].Bytes != 10*gb {
		t.Fatalf("%+v", g)
	}
	g = grow(7, now, nil, nil, map[string]map[string]int64{"image": {"": 3 * gb, "/a": 3 * gb, "/a/b": gb}})
	if g.Exact || g.Total != 3*gb || g.Left != 0 || g.Sources[0].Dir != "/a" {
		t.Fatalf("%+v", g)
	}
}
