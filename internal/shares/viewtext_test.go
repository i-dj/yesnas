package shares

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"yesnas/internal/i18n"
)

// the first line of the list is who owns the files; the view-changing script uses it for ID mapping
func TestViewText(t *testing.T) {
	const base = "/data/" + i18n.DiskPersonal
	got := viewText([]Folder{{Path: base, Hide: true}, {Path: base + "/www", Write: true}, {Path: "/mnt/pool4/a"}}, 1000, 1000)
	want := "owner 1000 1000\nhide " + base + "\nrw " + base + "/www\nro /mnt/pool4/a\n"
	if got != want {
		t.Errorf("got %q", got)
	}
}

// the generated script can be understood by sh
func TestViewScriptSyntax(t *testing.T) {
	pat := make([]string, len(hidden))
	for i, d := range hidden {
		pat[i] = d + "/*"
	}
	sh := strings.NewReplacer("ROOTS", strings.Join(hidden, " "), "PATTERN", strings.Join(pat, "|")).Replace(script)
	f := filepath.Join(t.TempDir(), "v.sh")
	os.WriteFile(f, []byte(sh), 0o644)
	if out, err := exec.Command("sh", "-n", f).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
