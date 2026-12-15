package webapps

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The resumable upload protocol (https://tus.io): POST creates an upload, PATCH sends the content, and after a broken
// connection HEAD says how much arrived, so sending goes on from there.

const (
	uploadsPath = "/api/uploads/"
	// The app adds this reply header once it has taken the file in (to the last PATCH, and to HEAD afterwards):
	// true when it already had the same content, false when the file is new
	duplicateHeader = "Upload-Duplicate"
)

var (
	errUnsupported = errors.New("the app doesn't take this kind of file")
	errRefused     = errors.New("The app refused the import. Open the app once with this account and check its import token")
	errFull        = errors.New("The app has no storage space left")
	errGone        = errors.New("the upload is gone")
	errDown        = errors.New("This app isn't running")

	stall   = 2 * time.Minute                                                 // sending stops when nothing moves for this long
	retries = []time.Duration{time.Second, 5 * time.Second, 15 * time.Second} // waits before trying again
)

// appClient talks to an app directly. It never follows redirects, so the token only goes to the app's own address.
var appClient = &http.Client{
	Transport: &http.Transport{
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       time.Minute,
		ResponseHeaderTimeout: 12 * time.Minute, // after the last byte the app reads a long video once more before it replies
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// sender sends files to one app for one user.
type sender struct {
	upstream, token, user, album string
}

// file is what send needs to know about a file.
type file struct {
	name     string
	size     int64
	modified time.Time
	body     io.ReadSeeker
}

// temporary is a failure worth trying again: no connection, or the app had a problem.
type temporary struct{ error }

func (t temporary) Unwrap() error { return t.error }

// send uploads one file; moved is told how many of its bytes have been sent so far. dup means the app already had it.
func (s sender) send(ctx context.Context, f file, moved func(sent int64)) (dup bool, err error) {
	var at string // the address of the upload once it is created
	for try := 0; ; try++ {
		var offset int64
		if at != "" {
			var taken bool
			if offset, taken, dup, err = s.offset(ctx, at); err == nil && taken {
				return dup, nil
			}
			// the upload is gone, or it all arrived but the app couldn't save it: start over
			if errors.Is(err, errGone) || err == nil && offset >= f.size {
				at, offset, err = "", 0, nil
			}
		}
		if err == nil && at == "" {
			at, err = s.create(ctx, f)
		}
		if err == nil {
			if dup, err = s.patch(ctx, at, f, offset, moved); err == nil {
				return dup, nil
			}
		}
		if ctx.Err() != nil || !errors.As(err, new(temporary)) || try >= len(retries) {
			return false, err
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(retries[try]):
		}
		err = nil
	}
}

func (s sender) create(ctx context.Context, f file) (string, error) {
	meta := []string{
		"filename " + base64.StdEncoding.EncodeToString([]byte(f.name)),
		"lastModified " + base64.StdEncoding.EncodeToString([]byte(strconv.FormatInt(f.modified.UnixMilli(), 10))),
	}
	if s.album != "" {
		meta = append(meta, "album "+base64.StdEncoding.EncodeToString([]byte(s.album)))
	}
	res, err := s.do(ctx, http.MethodPost, uploadsPath, nil, map[string]string{
		"Upload-Length": strconv.FormatInt(f.size, 10), "Upload-Metadata": strings.Join(meta, ","),
	})
	if err != nil {
		return "", err
	}
	if err := refusal(res, http.StatusCreated); err != nil {
		return "", err
	}
	// only the upload's ID is taken from the reply; the address stays the one the admin entered
	u, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		return "", errors.New("the app gave no upload address")
	}
	id := path.Base(u.Path)
	if id == "." || id == ".." || id == "/" || id == path.Base(uploadsPath) {
		return "", errors.New("the app gave no upload address")
	}
	return uploadsPath + url.PathEscape(id), nil
}

// offset asks how much of the upload arrived; taken means the app already has the whole file.
func (s sender) offset(ctx context.Context, at string) (n int64, taken, dup bool, err error) {
	res, err := s.do(ctx, http.MethodHead, at, nil, nil)
	if err != nil {
		return 0, false, false, err
	}
	if err := refusal(res, http.StatusOK, http.StatusNoContent); err != nil {
		return 0, false, false, err
	}
	n, err = strconv.ParseInt(res.Header.Get("Upload-Offset"), 10, 64)
	if err != nil || n < 0 {
		return 0, false, false, errors.New("the app gave a wrong upload position")
	}
	had := res.Header.Get(duplicateHeader)
	return n, had != "", had == "true", nil
}

func (s sender) patch(ctx context.Context, at string, f file, offset int64, moved func(int64)) (dup bool, err error) {
	if _, err := f.body.Seek(offset, io.SeekStart); err != nil {
		return false, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(stall, cancel)
	defer quiet.Stop()
	body := &meter{r: io.LimitReader(f.body, f.size-offset), sent: offset, size: f.size, moved: moved, quiet: quiet}
	// the connection may still be reading when the reply is there, and the file is used again for the next try
	defer body.close()
	res, err := s.do(ctx, http.MethodPatch, at, body, map[string]string{
		"Content-Type": "application/offset+octet-stream", "Upload-Offset": strconv.FormatInt(offset, 10),
		"Content-Length": strconv.FormatInt(f.size-offset, 10),
	})
	if bad := body.broken(); bad != nil {
		return false, bad // our own file can't be read; the app is fine
	}
	if err != nil {
		return false, err
	}
	if err := refusal(res, http.StatusNoContent, http.StatusOK); err != nil {
		return false, err
	}
	if res.Header.Get("Upload-Offset") != strconv.FormatInt(f.size, 10) {
		return false, temporary{errors.New("the app didn't receive the whole file")}
	}
	return res.Header.Get(duplicateHeader) == "true", nil
}

// do sends one request and reads the reply to the end.
func (s sender) do(ctx context.Context, method, at string, body io.Reader, head map[string]string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, s.upstream+at, body)
	if err != nil {
		return nil, err
	}
	for k, v := range head {
		r.Header.Set(k, v)
	}
	if n := r.Header.Get("Content-Length"); n != "" {
		r.ContentLength, _ = strconv.ParseInt(n, 10, 64)
		r.Header.Del("Content-Length")
	}
	r.Header.Set("Tus-Resumable", "1.0.0")
	r.Header.Set("X-Import-Token", s.token)
	r.Header.Set("X-On-Behalf-Of", s.user)
	res, err := appClient.Do(r)
	if err != nil {
		return nil, temporary{fmt.Errorf("%w (%w)", errDown, err)}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	return res, nil
}

// refusal turns a reply that isn't one of the expected ones into an error.
func refusal(res *http.Response, good ...int) error {
	for _, code := range good {
		if res.StatusCode == code {
			return nil
		}
	}
	switch c := res.StatusCode; {
	case c == http.StatusUnsupportedMediaType:
		return errUnsupported
	case c == http.StatusUnauthorized || c == http.StatusForbidden:
		return errRefused
	case c == http.StatusNotFound || c == http.StatusGone:
		return errGone
	case c == http.StatusInsufficientStorage:
		return errFull
	case c >= 500 || c == http.StatusConflict || c == http.StatusLocked || c == http.StatusTooManyRequests:
		return temporary{fmt.Errorf("the app replied %d", c)}
	default:
		return fmt.Errorf("the app replied %d", c)
	}
}

// meter reports how much was read, and puts off the alarm for a stalled connection each time something moves.
type meter struct {
	mu         sync.Mutex
	r          io.Reader
	sent, size int64
	moved      func(int64)
	quiet      *time.Timer
	err        error // reading the file failed
	closed     bool
}

func (m *meter) Read(b []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, errors.New("closed")
	}
	n, err := m.r.Read(b)
	m.sent += int64(n)
	if err == io.EOF && m.sent < m.size {
		err = io.ErrUnexpectedEOF // the file got shorter
	}
	if err != nil && err != io.EOF {
		m.err = err
	}
	if m.sent >= m.size || err != nil {
		m.quiet.Stop() // all sent: the app may now take its time to save the file
	} else {
		m.quiet.Reset(stall)
	}
	m.moved(m.sent)
	return n, err
}

func (m *meter) broken() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.err
}

func (m *meter) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
}
