package storage

import (
	"errors"
	"testing"

	"yesnas/internal/tasks"
)

func TestJob(t *testing.T) {
	HelperSocket = t.TempDir() + "/none.sock" // do not connect to the real component
	before := Layout{Disks: []Disk{{ID: "a"}, {ID: "b"}, {ID: "c", Empty: true}}, Pools: []Pool{{ID: "1", Name: "Old", Disks: []string{"a", "b"}}, {ID: "sys", System: true, Disks: []string{"s"}}}}
	if _, ok := before.newJob("format", request{Pool: "sys"}); ok {
		t.Fatal("system pool")
	}
	if _, ok := before.newJob("bench", request{Pool: "1"}); ok {
		t.Fatal("bench keeps the pool")
	}
	j, ok := before.newJob("format", request{Pool: "1", Name: "New"})
	if !ok {
		t.Fatal("no job")
	}
	s := New(nil, nil, nil)
	s.addJob(j)

	// after wiping the drives are empty, the storage pool is still shown, and the drives cannot be used
	during := Layout{Disks: []Disk{{ID: "a", Empty: true}, {ID: "b", Empty: true}, {ID: "c", Empty: true}}, Pools: []Pool{{ID: "sys", System: true}}}
	got := s.withJobs(during)
	if len(got.Pools) != 2 || got.Pools[1].ID != "1" || got.Pools[1].Doing == "" || got.Disks[0].Empty || got.Disks[1].Empty || !got.Disks[2].Empty {
		t.Fatalf("during: %+v", got)
	}
	if !during.Disks[0].Empty || len(during.Pools) != 1 {
		t.Fatal("changed the original")
	}
	if s.blocked(request{Disks: []string{"b"}}) == nil || s.blocked(request{Pool: "1"}) == nil || s.blocked(request{Disks: []string{"c"}}) != nil {
		t.Fatal("blocked")
	}

	// after a restart keep waiting, then judge by the result
	after := Layout{Pools: []Pool{{ID: "2", Name: "New", Disks: []string{"a", "b"}}}}
	for _, c := range []struct {
		l  Layout
		ok bool
	}{{after, true}, {during, false}, {Layout{Pools: []Pool{{ID: "1", Name: "New", Disks: []string{"a", "b"}}}}, false}} {
		s := New(nil, nil, nil)
		if err := s.settle(c.l)(j.key(), 0); !errors.Is(err, tasks.ErrPending) {
			t.Fatal("first", err)
		}
		var err error
		for err = tasks.ErrPending; errors.Is(err, tasks.ErrPending); {
			<-s.changed
			err = s.settle(c.l)(j.key(), 0)
		}
		if (err == nil) != c.ok || len(s.jobs) != 0 {
			t.Fatalf("outcome %v, want ok=%v", err, c.ok)
		}
	}
}
