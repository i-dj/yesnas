package pools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// unmountedFile lists the storage pools the user unmounted, one ID per line.
// Drives are mounted on their own when they appear; these stay as the user left them, also after a restart.
var unmountedFile = "/var/lib/yesnas/unmounted"

func unmountedList() []string {
	b, _ := os.ReadFile(unmountedFile)
	return strings.Fields(string(b))
}

func leftUnmounted(uuid string) bool { return slices.Contains(unmountedList(), uuid) }

// keepUnmounted adds the pool to the list (on) or takes it off.
func keepUnmounted(uuid string, on bool) {
	l := slices.DeleteFunc(unmountedList(), func(x string) bool { return x == uuid })
	if on {
		l = append(l, uuid)
	}
	if err := os.MkdirAll(filepath.Dir(unmountedFile), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(unmountedFile, []byte(strings.Join(l, "\n")+"\n"), 0o600)
}
