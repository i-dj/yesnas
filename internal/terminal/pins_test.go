package terminal

import (
	"slices"
	"testing"
)

func TestPinned(t *testing.T) {
	list, _ := pinned(nil, "htop", true)
	list, _ = pinned(list, "df -h", true)
	list, _ = pinned(list, "htop", true)
	if !slices.Equal(list, []string{"df -h", "htop"}) {
		t.Fatal(list)
	}
	if list, _ = pinned(list, "df -h", false); !slices.Equal(list, []string{"htop"}) {
		t.Fatal(list)
	}
	if _, err := pinned(list, " ", true); err == nil {
		t.Fatal("empty command")
	}
	if _, err := pinned(make([]string, maxPins), "x", true); err == nil {
		t.Fatal("too many")
	}
}
