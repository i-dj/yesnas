package backup

import (
	"cmp"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yesnas/internal/sharing"
)

// By default uses rclone's built-in WebDAV server; YESNAS_TEST_REMOTE (config file|root directory) can switch to another.
func testCloud(t *testing.T) *Service {
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip()
	}
	remote := os.Getenv("YESNAS_TEST_REMOTE")
	if remote == "" {
		const addr = "127.0.0.1:18223"
		cmd := exec.Command("rclone", "serve", "webdav", t.TempDir(), "--addr", addr, "--dir-cache-time", "0s")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		for range 50 {
			if c, err := net.Dial("tcp", addr); err == nil {
				c.Close()
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		conf := filepath.Join(t.TempDir(), "rclone.conf")
		write(t, conf, "[r]\ntype = webdav\nvendor = other\nurl = http://"+addr+"\n")
		remote = conf + "|r:"
	}
	return &Service{ctx: t.Context(), Configure: func(context.Context, string, string) (string, string, error) {
		file, root, _ := strings.Cut(remote, "|")
		return file, root, nil
	}}
}

func TestCloud(t *testing.T) {
	s := testCloud(t)
	a := t.TempDir()
	s.vols = &fakeVols{{Pool: "a", Path: a}}
	s.Net = func() []sharing.Volume { return []sharing.Volume{{Pool: "n", Path: "/none", Kind: "webdav"}} }
	dir := "Backup " + cmp.Or(os.Getenv("YESNAS_TEST_DIR"), "x")
	if n, err := s.tryCloud(&s.Net()[0], dir); err != nil || len(n) > 0 {
		t.Fatal(n, err)
	}
	src := filepath.Join(a, "Photos")
	write(t, src+"/same", "same")
	write(t, src+"/edit #1; a", "one")
	write(t, src+"/d/dé ep/gone", "gone")
	write(t, src+"/empty", "")
	write(t, src+"/.yesnas-upload-1", "part")
	write(t, src+"/café.txt", "nfd")
	_ = os.Symlink("same", src+"/link")
	j := Job{ID: "1", Folder: "job-1", Srcs: []string{src}, Mode: "inc", Versions: 3}
	d := Dest{Vol: "n", Dir: dir}
	defer func() { // a folder with something in it is visible
		write(t, src+"/x", "x")
		if _, err := s.copyTo(t.Context(), Job{ID: "2", From: map[string]string{src: "Pool 1"}, Srcs: []string{src}, Mode: "inc", Versions: 1}, Dest{Vol: "n", Dir: dir + "/direct"}, func(float64, int64) {}); err != nil {
			t.Error(err)
		}
		if n, err := s.tryCloud(&s.Net()[0], dir+"/direct"); err != nil || !slices.Contains(n, latest) {
			t.Error(n, err)
		}
	}()
	run := func() []int64 {
		t.Helper()
		r, err := s.copyTo(t.Context(), j, d, func(float64, int64) {})
		if err != nil {
			t.Fatal(err)
		}
		t.Log(r.note, r.size)
		return r.vers
	}
	check := func(ver int64, want map[string]string) {
		t.Helper()
		c, err := s.dial(t.Context(), &s.Net()[0], dir+"/"+j.Folder)
		if err != nil {
			t.Fatal(err)
		}
		defer c.close()
		to := t.TempDir()
		if err := c.restore(t.Context(), ver, "Photos", to, func(float64, int64) {}); err != nil {
			t.Error(err)
		}
		for f, text := range want {
			if got := read(filepath.Join(to, f)); got != text {
				t.Errorf("%s: %q, want %q", f, got, text)
			}
		}
	}
	first := map[string]string{"same": "same", "edit #1; a": "one", "d/dé ep/gone": "gone", "empty": "", "link": "same", "new": "-", ".yesnas-upload-1": "-"}
	one := run()[0]
	check(one, first)

	// same size and only the time changed; still transfer it
	write(t, src+"/edit #1; a", "two")
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(src+"/edit #1; a", later, later)
	_ = os.Remove(src + "/d/dé ep/gone")
	write(t, src+"/new", "new")
	second := map[string]string{"same": "same", "edit #1; a": "two", "d/dé ep/gone": "-", "new": "new", "link": "same"}
	v := run()
	two := v[0]
	if len(v) != 2 {
		t.Fatal(v)
	}
	check(one, first)
	check(two, second)

	write(t, src+"/edit #1; a", "three")
	v = run()
	check(one, first)
	check(two, second)
	check(v[0], map[string]string{"edit #1; a": "three", "new": "new"})

	// beyond the number kept, the oldest is cleaned up and the others are unaffected
	write(t, src+"/new", "newer")
	if v = run(); len(v) != 3 || v[2] != two {
		t.Fatal(v, two)
	}
	check(two, second)

	// for a folder without read permission, what is in the backup must not be treated as deleted
	if os.Getuid() != 0 {
		write(t, src+"/p/x", "private")
		run()
		_ = os.Chmod(src+"/p", 0)
		v = run()
		_ = os.Chmod(src+"/p", 0o755)
		check(v[0], map[string]string{"p/x": "private"})
	}

	j.Mode = "full"
	v = run()
	check(v[0], map[string]string{"edit #1; a": "three", "new": "newer"})
	check(v[1], map[string]string{"edit #1; a": "three", "p/x": "private"})

	j.Mode = "mirror"
	_ = os.Remove(src + "/same")
	if v = run(); len(v) != 1 {
		t.Fatal(v)
	}
	check(v[0], map[string]string{"same": "-", "new": "newer"})
	c, err := s.dial(t.Context(), &s.Net()[0], dir+"/"+j.Folder)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	for _, x := range []string{oldDir, fullDir} {
		if n, err := c.names(t.Context(), x); err != nil || len(n) > 0 {
			t.Error("left over", x, n, err)
		}
	}
	// on restore, what is already identical is not downloaded again
	to := t.TempDir()
	_ = c.restore(t.Context(), v[0], "Photos", to, func(float64, int64) {})
	i, _ := os.Stat(to + "/new")
	o, _ := os.Stat(src + "/new")
	if !i.ModTime().Equal(o.ModTime()) {
		t.Error("time not restored", i.ModTime(), o.ModTime())
	}
	_, _ = c.run(t.Context(), nil, "purge", strings.TrimSuffix(c.root, "/"+j.Folder))
}

func TestCloudResume(t *testing.T) {
	s := testCloud(t)
	src := t.TempDir()
	for _, n := range []string{"a", "b", "c"} {
		write(t, filepath.Join(src, n), strings.Repeat(n, 3<<20))
	}
	c, err := s.dial(t.Context(), &sharing.Volume{Pool: "n"}, "resume")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RCLONE_BWLIMIT", "2M")
	t.Setenv("RCLONE_TRANSFERS", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	from := []origin{{src, "x", 0}}
	if _, err := c.backup(ctx, from, "inc", 3, func(float64, int64) {}); err == nil {
		t.Fatal("not stopped")
	}
	t.Setenv("RCLONE_BWLIMIT", "off")
	r, err := c.backup(t.Context(), from, "inc", 3, func(float64, int64) {})
	if err != nil || len(r.vers) != 1 || !strings.Contains(r.note, "6.3 MB") && !strings.Contains(r.note, "3.1 MB") {
		t.Fatal("did not continue", r, err)
	}
	to := t.TempDir()
	if err := c.restore(t.Context(), r.vers[0], "x", to, func(float64, int64) {}); err != nil || read(to+"/b") != strings.Repeat("b", 3<<20) {
		t.Fatal(err)
	}
}

func TestExplain(t *testing.T) {
	for why, want := range map[string]string{"dial tcp: connection refused": "Can't connect", "507 Insufficient Storage": "out of space", "x": "x"} {
		if got := explain(why).Error(); !strings.Contains(got, want) {
			t.Error(got)
		}
	}
}
