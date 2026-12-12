package containers

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestIconNames(t *testing.T) {
	for image, want := range map[string]string{
		"tomcat:9.0-jdk11": "tomcat", "vaultwarden/server:latest": "vaultwarden", "portainer/portainer-ce": "portainer", "lscr.io/linuxserver/sonarr:latest": "sonarr",
		"localhost:5000/nginx": "nginx", "emby/embyserver": "emby", "ghcr.io/getarcaneapp/manager": "getarcane",
	} {
		if got := iconNames(image); !slices.Contains(got, want) {
			t.Errorf("%s: %v", image, got)
		}
	}
	if got := iconNames("lscr.io/linuxserver/sonarr"); slices.Contains(got, "linuxserver") || slices.Contains(got, "lscr-io") {
		t.Error(got)
	}
}

func TestOwnDir(t *testing.T) {
	root := t.TempDir()
	s := &Service{root: root}
	s.prefs.Store(&Prefs{})
	_ = os.MkdirAll(root+"/app/data", 0o755)
	_ = os.MkdirAll(root+"/proj", 0o755)
	_ = os.WriteFile(root+"/proj/compose.yaml", nil, 0o644)
	_ = os.Symlink("/etc", root+"/link")
	for _, x := range []struct {
		dir     string
		project bool
		want    bool
	}{
		{"app", false, true}, {"proj", true, true}, {"proj", false, false}, {"link", false, false}, {"none", false, false}, {"", false, false}, {"../" + filepath.Base(root), false, false}, {"app/data", false, false},
	} {
		if got := s.ownDir(filepath.Join(root, x.dir), x.project); got != x.want {
			t.Errorf("%q %v", x.dir, got)
		}
	}
}
