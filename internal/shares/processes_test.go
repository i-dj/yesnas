package shares

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A container's process with the same user number is not the account's.
func TestProcesses(t *testing.T) {
	dir := t.TempDir()
	host, container := filepath.Join(dir, "host"), filepath.Join(dir, "container")
	proc := filepath.Join(dir, "proc")
	add := func(pid, root, uids string) {
		p := filepath.Join(proc, pid)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "status"), []byte("Name:\tx\nUid:\t"+uids+"\nGid:\t0\t0\t0\t0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(root, filepath.Join(p, "root")); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{host, container} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	add("10", host, "999\t999\t999\t999")
	add("11", host, "0\t999\t0\t0")
	add("12", host, "1000\t1000\t1000\t1000")
	add("13", host, "9990\t9990\t9990\t9990")
	add("20", container, "999\t999\t999\t999")

	got := processes(proc, host, "999")
	slices.Sort(got)
	if !slices.Equal(got, []int{10, 11}) {
		t.Fatalf("got %v, want [10 11]", got)
	}
}
