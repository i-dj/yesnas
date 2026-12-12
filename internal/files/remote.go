package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"yesnas/internal/events"
)

// clouds is the device numbers of storages mounted with rclone. Every folder viewed there requires asking the other side, so save where possible.
func clouds() map[uint64]bool {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	return parseClouds(string(b))
}

func parseClouds(info string) map[uint64]bool {
	out := map[uint64]bool{}
	for l := range strings.Lines(info) {
		head, tail, ok := strings.Cut(l, " - ")
		f := strings.Fields(head)
		if !ok || len(f) < 3 || !strings.HasPrefix(tail, "fuse.rclone ") {
			continue
		}
		var major, minor uint32
		if n, _ := fmt.Sscanf(f[2], "%d:%d", &major, &minor); n == 2 {
			out[unix.Mkdev(major, minor)] = true
		}
	}
	return out
}

// each does several things at the same time and returns the successful ones in the original order.
func each[A, B any](list []A, f func(A) (B, error)) []B {
	res, ok := make([]B, len(list)), make([]bool, len(list))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, x := range list {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			v, err := f(x)
			res[i], ok[i] = v, err == nil
		})
	}
	wg.Wait()
	out := make([]B, 0, len(list))
	for i, v := range res {
		if ok[i] {
			out = append(out, v)
		}
	}
	return out
}

// soon is like each but waits at most three seconds: items in unresponsive network storage are not listed for now.
func soon[A, B any](list []A, f func(A) (B, error)) []B {
	type result struct {
		i  int
		v  B
		ok bool
	}
	done := make(chan result, len(list))
	go func() {
		slots := make(chan struct{}, 64)
		for i, x := range list {
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				v, err := f(x)
				done <- result{i, v, err == nil}
			}()
		}
	}()
	res := make([]result, len(list))
	late := time.After(3 * time.Second)
wait:
	for range list {
		select {
		case r := <-done:
			res[r.i] = r
		case <-late:
			break wait
		}
	}
	out := make([]B, 0, len(list))
	for _, r := range res {
		if r.ok {
			out = append(out, r.v)
		}
	}
	return out
}

// removeCloud deletes dir: deleting one by one is too slow, so delete several files at the same time.
func removeCloud(dir string) error {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		each(files, func(p string) (struct{}, error) { return struct{}{}, os.Remove(p) })
	}
	return plain(os.RemoveAll(dir))
}

// slowly does something that may take a long time on a cloud drive. Over one second it shows in the tasks; over 25 seconds the web page stops waiting, with later set to true.
func (s *Service) slowly(name string, work func() error) (later bool, err error) {
	done := make(chan error, 1)
	gone := make(chan struct{})
	go func() {
		res := make(chan error, 1)
		go func() { res <- work() }()
		var err error
		select {
		case err = <-res:
		case <-time.After(time.Second):
			_, end := s.jobs.BeginProgress(source, name, "")
			err = <-res
			end(err)
		}
		select {
		case <-gone: // the web page is no longer waiting
			if err != nil {
				s.rec.Record(events.Error, source, fmt.Sprintf("%s failed: %s", name, err.Error()))
			}
		default:
		}
		done <- err
	}()
	select {
	case err := <-done:
		return false, err
	case <-time.After(25 * time.Second):
		close(gone)
		return true, nil
	}
}
