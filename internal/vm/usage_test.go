package vm

import (
	"testing"
	"time"
)

func TestUsage(t *testing.T) {
	var u usage
	at := time.Unix(1000, 0)
	u.add(at, counts{read: 100, down: 1000, net: true}, 0, 0)
	if len(u.list) != 0 {
		t.Fatal("no speed yet on the first sample")
	}
	u.add(at.Add(time.Second), counts{read: 999}, 0, 0) // too close, not recorded
	u.add(at.Add(4*time.Second), counts{read: 500, down: 5000, up: 400, net: true}, 7, 8)
	if len(u.list) != 1 || u.list[0] != (Point{T: 1004_000, CPU: 7, Mem: 8, Read: 100, Down: 1000, Up: 100}) {
		t.Fatalf("%+v", u.list)
	}
	u.add(at.Add(8*time.Second), counts{read: 1}, 0, 0) // must not be negative when counting restarts
	if p := u.list[1]; p.Read != 0 || p.Down != 0 {
		t.Fatalf("%+v", p)
	}
	for i := range 100 {
		u.add(at.Add(time.Duration(i+4)*3*time.Second), counts{}, float64(i), 0)
	}
	if len(u.list) != points || u.list[points-1].CPU != 99 {
		t.Fatal(len(u.list))
	}
}
