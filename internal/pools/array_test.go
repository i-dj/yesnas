package pools

import (
	"testing"

	"yesnas/internal/storage"
)

func TestRoomy(t *testing.T) {
	const tb = 1_000_000_000_000
	disk := func(name string, size uint64) member {
		b := block{Kname: name, Size: size}
		return member{b, b}
	}
	a := storage.Array{Need: tb, Members: map[string]string{"old": "faulty"}}
	for _, c := range []struct {
		name string
		t    target
		want bool
	}{
		{"all bigger", target{members: []member{disk("a", 4*tb), disk("b", 4*tb)}}, true},
		{"old disk does not count", target{members: []member{disk("a", 4*tb), disk("b", 4*tb), disk("old", tb)}}, true},
		{"one small", target{members: []member{disk("a", 4*tb), disk("b", tb)}}, false},
		{"slightly bigger", target{members: []member{disk("a", tb+tb/50), disk("b", 4*tb)}}, false},
	} {
		if got := c.t.roomy(a); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	a.Degraded = true
	if (&target{members: []member{disk("a", 4*tb)}}).roomy(a) {
		t.Error("degraded array must not grow")
	}
}
