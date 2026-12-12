package vm

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Image is a system that can be downloaded automatically; the address and checksum are read from the official site every time, so it is always the latest version.
type Image struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	find func(ctx context.Context) (remote, error)
}

type remote struct{ url, sum string }

var Images = []Image{
	{"ubuntu", "Ubuntu Server", sums("https://releases.ubuntu.com/26.04/", `-live-server-amd64\.iso$`)},
	{"debian", "Debian", sums("https://cdimage.debian.org/debian-cd/current/amd64/iso-cd/", `^debian-[\d.]+-amd64-netinst\.iso$`)},
	{"alpine", "Alpine Linux", alpine},
	{"desktop", "Ubuntu Desktop", sums("https://releases.ubuntu.com/26.04/", `-desktop-amd64\.iso$`)},
}

func fetch(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("Couldn't connect to the download site")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("The download site returned %d", res.StatusCode)
	}
	return res.Body, nil
}

var hexSum = regexp.MustCompile(`^[0-9a-f]{64}$`)

// sums finds the file name in SHA256SUMS; the last one when there are several.
func sums(base, pattern string) func(context.Context) (remote, error) {
	match := regexp.MustCompile(pattern)
	return func(ctx context.Context) (out remote, err error) {
		b, err := fetch(ctx, base+"SHA256SUMS")
		if err != nil {
			return out, err
		}
		defer b.Close()
		for l := bufio.NewScanner(io.LimitReader(b, 1<<20)); l.Scan(); {
			f := strings.Fields(l.Text())
			if len(f) == 2 && hexSum.MatchString(f[0]) {
				if name := strings.TrimPrefix(f[1], "*"); match.MatchString(name) {
					out = remote{base + name, f[0]}
				}
			}
		}
		if out.url == "" {
			err = errors.New("Couldn't find this system on the official site")
		}
		return out, err
	}
}

func alpine(ctx context.Context) (out remote, err error) {
	const base = "https://dl-cdn.alpinelinux.org/alpine/latest-stable/releases/x86_64/"
	b, err := fetch(ctx, base+"latest-releases.yaml")
	if err != nil {
		return out, err
	}
	defer b.Close()
	file := ""
	for l := bufio.NewScanner(io.LimitReader(b, 1<<20)); l.Scan(); {
		k, v, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l.Text()), "-")), ": ")
		v = strings.Trim(v, `"' `)
		switch {
		case k == "file":
			file = v
		case k == "sha256" && strings.HasPrefix(file, "alpine-virt-") && strings.HasSuffix(file, ".iso") && hexSum.MatchString(v):
			return remote{base + path.Base(file), v}, nil
		}
	}
	return out, errors.New("Couldn't find this system on the official site")
}

// download downloads r to dir and verifies it; one downloaded before is used directly, and a broken one resumes.
func download(ctx context.Context, r remote, dir string, step func(float64)) (string, error) {
	to := filepath.Join(dir, path.Base(r.url))
	if _, err := os.Stat(to); err == nil {
		return to, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	part := to + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	have, err := io.Copy(h, f)
	if err != nil {
		return "", err
	}
	for tries := 0; ; tries++ {
		n, done, err := pull(ctx, r.url, f, h, have, step)
		if have += n; done {
			break
		}
		if n > 0 {
			tries = 0
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if tries >= 5 {
			return "", err
		}
		time.Sleep(3 * time.Second)
	}
	if hex.EncodeToString(h.Sum(nil)) != r.sum {
		_ = os.Remove(part)
		return "", errors.New("The download is incomplete. Try again.")
	}
	return to, errors.Join(f.Sync(), os.Rename(part, to))
}

func pull(ctx context.Context, url string, f *os.File, h io.Writer, have int64, step func(float64)) (n int64, done bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, false, err
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, false, errors.New("Couldn't connect to the download site")
	}
	defer res.Body.Close()
	switch {
	case have > 0 && res.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		return 0, true, nil // already fully downloaded; verification decides
	case have > 0 && res.StatusCode == http.StatusOK: // resuming is not supported; skip what is already there
		if _, err := io.CopyN(io.Discard, res.Body, have); err != nil {
			return 0, false, errors.New("The download was interrupted")
		}
	case res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent:
		return 0, false, fmt.Errorf("The download site returned %d", res.StatusCode)
	}
	total := res.ContentLength
	if res.StatusCode == http.StatusPartialContent {
		total += have
	}
	buf, last := make([]byte, 1<<20), time.Time{}
	for {
		k, err := res.Body.Read(buf)
		if k > 0 {
			if _, err := f.WriteAt(buf[:k], have+n); err != nil {
				return n, false, errors.New("Couldn't write the file. There may not be enough space.")
			}
			_, _ = h.Write(buf[:k])
			n += int64(k)
			if total > 0 && time.Since(last) > time.Second {
				last = time.Now()
				step(float64(have+n) / float64(total) * 100)
			}
		}
		if err == io.EOF {
			return n, total <= 0 || have+n >= total, errors.New("The download was interrupted")
		}
		if err != nil {
			return n, false, errors.New("The download was interrupted")
		}
	}
}
