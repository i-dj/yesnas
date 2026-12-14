package files

import (
	"testing"
	"time"
)

func TestMountOf(t *testing.T) {
	list := parseMounts("/dev/sda1 / ext4 rw 0 0\n//nas/share/My\\040Files /mnt/smb cifs rw 0 0\nr: /mnt/cloud1 fuse.rclone rw 0 0\n")
	if len(list) != 2 || list[0].dir != "/mnt/smb" {
		t.Fatalf("mounts: %+v", list)
	}
	for path, want := range map[string]string{"/mnt/smb/a.txt": "/mnt/smb", "/mnt/smb": "/mnt/smb", "/mnt/smbx/a": "", "/data/a": "", "/mnt/cloud1/x/y": "/mnt/cloud1"} {
		if got := mountOf(list, path); got != want {
			t.Errorf("mountOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestSoonPathsSkipsStuck(t *testing.T) {
	list := netMounts()
	if len(list) == 0 {
		t.Skip("no network storage mounted here")
	}
	m := list[0].dir
	stuck.Lock()
	stuck.until[m] = time.Now().Add(time.Minute)
	stuck.Unlock()
	defer func() {
		stuck.Lock()
		delete(stuck.until, m)
		stuck.Unlock()
	}()
	called := false
	start := time.Now()
	soonPaths([]string{m + "/x"}, func(string) (int, error) { called = true; return 0, nil })
	if called || time.Since(start) > time.Second {
		t.Fatal("an item on stuck storage was asked")
	}
}

func TestSoonAtRemembersUntilItAnswers(t *testing.T) {
	list := netMounts()
	if len(list) == 0 {
		t.Skip("no network storage mounted here")
	}
	m := list[0].dir
	defer func() {
		stuck.Lock()
		delete(stuck.until, m)
		stuck.Unlock()
	}()
	hang, back := make(chan struct{}), make(chan struct{})
	soonAt([]string{m + "/x"}, func(p string) string { return p }, func(string) (int, error) {
		<-hang
		defer close(back)
		return 0, nil
	})
	stuck.Lock()
	held := time.Now().Before(stuck.until[m])
	stuck.Unlock()
	if !held {
		t.Fatal("storage that did not answer was not remembered")
	}
	close(hang)
	<-back
	time.Sleep(10 * time.Millisecond)
	stuck.Lock()
	_, still := stuck.until[m]
	stuck.Unlock()
	if still {
		t.Fatal("storage that answered again is still skipped")
	}
}
