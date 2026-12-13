package pools

import (
	"path/filepath"
	"testing"
)

func TestUnmountedIsRemembered(t *testing.T) {
	unmountedFile = filepath.Join(t.TempDir(), "unmounted")
	if leftUnmounted("a") {
		t.Fatal("nothing unmounted yet")
	}
	keepUnmounted("a", true)
	keepUnmounted("b", true)
	keepUnmounted("a", true)
	if !leftUnmounted("a") || !leftUnmounted("b") {
		t.Fatal("unmounted pools are remembered")
	}
	keepUnmounted("a", false)
	if leftUnmounted("a") || !leftUnmounted("b") {
		t.Fatal("mounting again takes only that pool off the list")
	}
}
