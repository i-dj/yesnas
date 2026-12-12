package auth

import (
	"context"
	"path/filepath"
	"testing"

	"yesnas/internal/i18n"
)

// Personal folders: a member can enter only their own, even with permission on the whole storage pool; admins can enter all.
func TestPersonalFolders(t *testing.T) {
	const base = "/mnt/pool4/" + i18n.DiskPersonal
	PersonalBase = func(string) string { return base }
	PersonalDir = func(n string) string { return filepath.Join(base, n) }
	defer func() { PersonalBase, PersonalDir = nil, nil }()
	member := func(name string, data ...Folder) context.Context {
		return context.WithValue(context.WithValue(context.Background(), nameKey{}, name), pathKey{}, append(data, Folder{Path: PersonalDir(name), Write: true}))
	}
	pool := Folder{Path: "/mnt/pool4", Write: true}
	cases := []struct {
		ctx   context.Context
		path  string
		write bool
		ok    bool
	}{
		{member("wanger"), base + "/wanger/a.txt", true, true},
		{member("wanger"), base + "/wanger", false, true},
		{member("wanger"), base + "/dj/a.txt", false, false},
		{member("wanger", pool), base + "/dj", false, false},
		{member("wanger", pool), base, false, false},
		{member("wanger", pool), base + "/../" + i18n.DiskPersonal + "/dj", false, false},
		{member("wanger", pool), "/mnt/pool4/Photos", true, true},
		{member("wanger", pool), base + "Photos", false, true},
		{member("wanger"), "/mnt/pool4/Photos", false, false},
		{context.WithValue(context.Background(), nameKey{}, "dj"), base + "/wanger", true, true},
	}
	for _, c := range cases {
		if err := CheckPath(c.ctx, c.path, c.write); (err == nil) != c.ok {
			t.Errorf("%s %s write=%v: got %v, want ok=%v", Name(c.ctx), c.path, c.write, err, c.ok)
		}
	}
}
