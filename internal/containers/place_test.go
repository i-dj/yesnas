package containers

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPlace(t *testing.T) {
	tmp := t.TempDir()
	s := &Service{root: filepath.Join(tmp, "home")}
	s.prefs.Store(&Prefs{Dir: "/a/docker", Past: []string{"/b/docker", "/a/docker"}})
	if s.place() != "/a/docker" || !slices.Equal(s.places(), []string{s.root, "/a/docker", "/b/docker"}) {
		t.Error(s.places())
	}
	for in, want := range map[string]string{"": "", s.root: "", tmp: tmp + "/docker", tmp + "/docker": tmp + "/docker"} {
		if got, err := s.choose(in); err != nil || got != want {
			t.Error(in, got, err)
		}
	}
	if list, _ := os.ReadDir(tmp + "/docker"); len(list) > 0 {
		t.Error("temporary file left behind")
	}
	for _, bad := range []string{"/", "x", tmp + "/a:b", tmp + "/no/such"} {
		if _, err := s.choose(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	if !offline("/mnt/no-such-pool/docker/x") || offline("/home/x/y/z") {
		t.Error("offline")
	}
	// apps in directories used before can be cleaned up too, but not elsewhere
	s.prefs.Store(&Prefs{Past: []string{tmp + "/docker"}})
	for _, d := range []string{"/docker/app", "/else/app"} {
		_ = os.MkdirAll(tmp+d, 0o755)
	}
	if !s.ownDir(tmp+"/docker/app", false) || s.ownDir(tmp+"/else/app", false) {
		t.Error("ownDir")
	}
}
