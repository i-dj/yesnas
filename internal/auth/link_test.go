package auth

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"yesnas/internal/i18n"
)

// A link in your own folder that points into another person's personal folder doesn't work; links to places you can use work as usual
func TestPersonalLink(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, i18n.DiskPersonal)
	for _, d := range []string{i18n.DiskPersonal + "/www", i18n.DiskPersonal + "/admin", "pub"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(base, "admin", "s.txt"), []byte("s"), 0o644)
	os.Symlink(filepath.Join(base, "admin"), filepath.Join(base, "www", "peek"))
	os.Symlink(filepath.Join(root, "pub"), filepath.Join(base, "www", "public"))
	PersonalBase = func(string) string { return base }
	PersonalDir = func(n string) string { return filepath.Join(base, n) }
	defer func() { PersonalBase, PersonalDir = nil, nil }()
	ctx := context.WithValue(context.WithValue(context.Background(), nameKey{}, "www"), pathKey{}, []Folder{{Path: root, Write: true}, {Path: filepath.Join(base, "www"), Write: true}})
	for p, ok := range map[string]bool{
		i18n.DiskPersonal + "/www/peek/s.txt": false,
		i18n.DiskPersonal + "/www/peek":       false,
		i18n.DiskPersonal + "/www/public":     true,
		i18n.DiskPersonal + "/www/public/new": true,
		i18n.DiskPersonal + "/admin/s.txt":    false,
		"pub":                                 true,
	} {
		if err := CheckPath(ctx, filepath.Join(root, p), false); (err == nil) != ok {
			t.Errorf("%s: %v", p, err)
		}
	}
	// a read-only member's own folder is read-only too
	ro := context.WithValue(context.WithValue(context.Background(), nameKey{}, "www"), pathKey{}, []Folder{{Path: filepath.Join(base, "www")}})
	if CheckPath(ro, filepath.Join(base, "www", "a.txt"), true) == nil || CheckPath(ro, filepath.Join(base, "www", "a.txt"), false) != nil {
		t.Error("read-only own folder")
	}
}
