package backup

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/text/unicode/norm"

	"yesnas/internal/sharing"
)

// cloudy are the types uploaded directly with rclone. Mounted folders can't be used: they write to a local cache first and then upload, so you can't tell whether the upload finished.
func cloudy(kind string) bool { return kind != "" && kind != "smb" && kind != "nfs" }

// cloud is a job's folder on the remote.
type cloud struct {
	conf, root, tmp string
	done            func()
	single          bool // only one connection at a time
}

// dial prepares the account; call close when done, as it holds the password.
func (s *Service) dial(ctx context.Context, v *sharing.Volume, dir string) (*cloud, error) {
	if s.Configure == nil {
		return nil, errors.New("The storage isn't connected")
	}
	tmp, err := os.MkdirTemp(os.Getenv("XDG_RUNTIME_DIR"), "yesnas-backup-")
	if err != nil {
		return nil, err
	}
	c := &cloud{tmp: tmp, single: v.Kind == "ftp"}
	if s.Renew != nil {
		c.done = func() { s.Renew(v.Pool, tmp) }
	}
	if c.conf, c.root, err = s.Configure(ctx, v.Pool, tmp); err != nil {
		c.close()
		return nil, err
	}
	if !strings.HasSuffix(c.root, ":") {
		c.root = strings.TrimSuffix(c.root, "/") + "/"
	}
	c.root += dir
	return c, nil
}

func (c *cloud) close() {
	if c.done != nil {
		c.done()
	}
	_ = os.RemoveAll(c.tmp)
}

// together does several things at once: a cloud drive takes seconds to answer each time, so doing them in a queue is very slow.
// Each except the first uses its own copy of the config: rclone rewrites it when renewing a login, and changing it concurrently would fail.
func (c *cloud) together(list ...func(c *cloud) error) error {
	var g errgroup.Group
	if c.single {
		g.SetLimit(1)
	}
	conf, err := os.ReadFile(c.conf)
	if err != nil {
		return err
	}
	for i, f := range list {
		x := *c
		if i > 0 {
			x.conf = filepath.Join(c.tmp, fmt.Sprintf("rclone-%d.conf", i))
			if err := os.WriteFile(x.conf, conf, 0o600); err != nil {
				return errors.Join(err, g.Wait())
			}
		}
		g.Go(func() error { return f(&x) })
	}
	return g.Wait()
}

func (c *cloud) at(p ...string) string { return c.root + "/" + path.Join(p...) }

var errMissing = errors.New("Remote folder not found")

// run runs rclone; step receives how many bytes have been transferred this time.
func (c *cloud) run(ctx context.Context, step func(int64), args ...string) ([]byte, error) {
	all := append([]string{"-n10", "ionice", "-c2", "-n7", "rclone", "--config", c.conf, "--contimeout", "15s", "--timeout", "5m", "--low-level-retries", "5", "--ftp-force-list-hidden", "--use-json-log", "--stats", "1s", "--stats-log-level", "NOTICE"}, args...)
	cmd := exec.CommandContext(ctx, "nice", all...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 20 * time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	logs, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New("rclone isn't installed")
	}
	why := ""
	for r := bufio.NewReader(logs); ; {
		l, e := r.ReadBytes('\n')
		var x struct {
			Level, Msg string
			Stats      *struct{ Bytes int64 }
		}
		switch {
		case json.Unmarshal(l, &x) != nil:
			why = cmp.Or(strings.TrimSpace(string(l)), why)
		case x.Stats != nil && step != nil:
			step(x.Stats.Bytes)
		case x.Level == "error" || x.Level == "critical" || x.Level == "fatal":
			if why == "" || !strings.HasPrefix(x.Msg, "Attempt ") && !strings.HasPrefix(x.Msg, "Failed to") {
				why = x.Msg
			}
		}
		if e != nil {
			break
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, errors.New("Stopped")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if exit.ExitCode() == 3 {
			return nil, errMissing
		}
		return nil, explain(why)
	}
	return out.Bytes(), err
}

// again is an error that may go away if retried after a while.
type again struct{ error }

func soft(err error) bool {
	var x again
	return errors.As(err, &x)
}

// pause waits a while before retrying; returns false when stopped.
var pause = func(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func explain(why string) error {
	low := strings.ToLower(why)
	has := func(list ...string) bool {
		for _, x := range list {
			if strings.Contains(low, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("no space", "quota", "507 ", "insufficient storage", "disk full"):
		return errors.New("The destination is out of space")
	case has("413 ", "entity too large", "entitytoolarge"):
		return errors.New("A file is larger than the destination allows: " + why)
	case has("429 ", "too many requests", "slowdown", "503 "):
		return again{errors.New("The destination is limiting requests. Try again in a little while.")}
	case has("401 ", "unable to authenticate", "530 ", "invalidaccesskey", "signaturedoesnotmatch"):
		return errors.New("Incorrect account or password")
	case has("permission denied", "403 ", "accessdenied", "access denied", "550 "):
		return errors.New("The destination doesn't allow writing")
	case has("no such host", "connection refused", "i/o timeout", "no route", "connection reset", "eof"):
		return again{errors.New("Can't connect to the server")}
	}
	slog.Warn("backup rclone", "err", why)
	// OneDrive often does this; it has probably already been received
	if has("resourcemodified", "etag mismatch", "upload session", "409 ", "500 ", "502 ", "504 ") {
		return again{errors.New("A temporary error occurred. Try again in a little while.")}
	}
	why, _, _ = strings.Cut(why, " returned body:")
	return again{errors.New("Transfer failed: " + cmp.Or(why, "no reason given"))}
}

/* —— remote files —— */

type object struct {
	path string // actual name on the remote
	size int64  // -1 means unknown
}

// nfc is used to compare names: some cloud drives change a name to another Unicode form that looks the same.
func nfc(p string) string { return norm.NFC.String(p) }

// list lists all files in dir; empty when dir doesn't exist, and other errors must not be treated as empty.
func (c *cloud) list(ctx context.Context, dir string) (map[string]object, error) {
	b, err := c.run(ctx, nil, "lsjson", "-R", "--files-only", "--no-mimetype", "--no-modtime", c.at(dir))
	if errors.Is(err, errMissing) {
		return map[string]object{}, nil
	}
	var list []struct {
		Path string
		Size int64
	}
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	out := make(map[string]object, len(list))
	for _, x := range list {
		out[nfc(x.Path)] = object{x.Path, x.Size}
	}
	return out, err
}

// names lists the first-level names in dir.
func (c *cloud) names(ctx context.Context, dir string) ([]string, error) {
	b, err := c.run(ctx, nil, "lsf", c.at(dir))
	if errors.Is(err, errMissing) {
		return nil, nil
	}
	var out []string
	for l := range strings.Lines(string(b)) {
		out = append(out, strings.TrimSuffix(strings.TrimSuffix(l, "\n"), "/"))
	}
	return out, err
}

// only writes out the file list and returns rclone's arguments.
func (c *cloud) only(files []string) ([]string, error) {
	f := filepath.Join(c.tmp, "files")
	return []string{"--files-from-raw", f, "--no-traverse"}, os.WriteFile(f, []byte(strings.Join(files, "\n")+"\n"), 0o600)
}

func (c *cloud) with(ctx context.Context, step func(int64), files []string, args ...string) error {
	if len(files) == 0 {
		return nil
	}
	more, err := c.only(files)
	if err == nil {
		_, err = c.run(ctx, step, append(args, more...)...)
	}
	return err
}

func (c *cloud) purge(ctx context.Context, dir string) error {
	_, err := c.run(ctx, nil, "purge", c.at(dir))
	if errors.Is(err, errMissing) {
		return nil
	}
	return err
}

func (c *cloud) save(ctx context.Context, name string, m manifest) error {
	w, err := os.CreateTemp(c.tmp, "manifest-")
	if err != nil {
		return err
	}
	z := gzip.NewWriter(w)
	if err := errors.Join(json.NewEncoder(z).Encode(m), z.Close(), w.Close()); err != nil {
		return err
	}
	defer os.Remove(w.Name())
	return c.put(ctx, w.Name(), name)
}

// put uploads a small file. On error, read it back and check; if it was actually received, count it as success, otherwise retry.
func (c *cloud) put(ctx context.Context, f, name string) error {
	want, err := os.ReadFile(f)
	if err != nil {
		return err
	}
	for i := 1; ; i++ {
		_, err = c.run(ctx, nil, "copyto", "--retries", "1", "--ignore-times", f, c.at(name))
		if err == nil || !soft(err) || !pause(ctx, time.Duration(i)*2*time.Second) {
			return err
		}
		if b, e := c.run(ctx, nil, "cat", c.at(name)); e == nil && bytes.Equal(b, want) {
			return nil
		}
		if i == 4 {
			return err
		}
	}
}

// load reads back a list; broken means the content is damaged, for example the last write stopped halfway.
func (c *cloud) load(ctx context.Context, name string) (m manifest, broken bool, err error) {
	b, err := c.run(ctx, nil, "cat", c.at(name))
	if err != nil {
		return m, false, err
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err == nil {
		b, err = io.ReadAll(z)
	}
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	return m, err != nil, err
}
