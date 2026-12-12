package sharing

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/webdav"

	"yesnas/internal/auth"
	"yesnas/internal/i18n"
	"yesnas/internal/shares"
	"yesnas/internal/snaps"
	"yesnas/internal/steady"
)

const davPrefix = "/dav"

var errDenied = &fs.PathError{Op: "webdav", Path: "", Err: fs.ErrPermission}

// davShare is a share this user can open with WebDAV.
type davShare struct {
	id, name, path string
	write, recycle bool
	whole          bool   // the whole storage pool: the snapshot folder is not shown and cannot be touched
	hide           string // location in the share of the level that holds personal folders: not shown and cannot be entered
}

// davShares lists the shares user can access with WebDAV.
func (s *Service) davShares(ctx context.Context, user int64) (tree, error) {
	users, err := s.login.Users(ctx)
	if err != nil {
		return nil, err
	}
	d := s.snapshot()
	t := d.dav(users, user, s.path)
	base := ""
	if s.Personal != nil {
		base = s.Personal()
	}
	if base == "" {
		return t, nil
	}
	// hide others' personal folders from the share
	for i := range t {
		if rel, err := filepath.Rel(t[i].path, base); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, "../") {
			t[i].hide = filepath.ToSlash(rel)
		}
	}
	// the user's own personal folder is "My Files"; if a share has the same name, yield to the share
	i := slices.IndexFunc(users, func(u auth.User) bool { return u.ID == user })
	if i < 0 || slices.ContainsFunc(t, func(x davShare) bool { return strings.EqualFold(x.name, personalName) }) {
		return t, nil
	}
	if dir, write := d.personalOf(base, users[i]); dir != "" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			t = append(t, davShare{id: personalID, name: personalName, path: dir, write: write})
		}
	}
	return t, nil
}

// the user's own personal folder in WebDAV
const personalID, personalName = "personal", i18n.SharePersonal

// hidden says whether rest in the share is the hidden level or inside it; links pointing there count too
func (x *davShare) hidden(rest string) bool {
	if x.hide == "" {
		return false
	}
	under := func(p, dir string) bool {
		return strings.EqualFold(p, dir) || len(p) > len(dir) && strings.EqualFold(p[:len(dir)+1], dir+"/")
	}
	return under(path.Clean(rest), x.hide) || under(auth.Resolve(filepath.Join(x.path, rest)), auth.Resolve(filepath.Join(x.path, x.hide)))
}

func (d doc) dav(users []auth.User, user int64, at func(Share) string) tree {
	out := tree{}
	for i, y := range d.spec(users).Shares {
		x, write := d.Shares[i], slices.Contains(y.Write, user)
		if p := at(x); p != "" && slices.Contains(x.Proto, webDAV) && (write || slices.Contains(y.Read, user)) {
			out = append(out, davShare{id: x.ID, name: x.Name, path: p, write: write, recycle: x.Recycle, whole: x.Dir == ""})
		}
	}
	return out
}

// browser says it was opened directly by a browser, not a WebDAV client
func browser(r *http.Request) bool {
	return (r.Method == "GET" || r.Method == "HEAD") && strings.Contains(r.Header.Get("Accept"), "text/html")
}

// DAV serves WebDAV at /dav/: log in with a YesNAS account; permissions are the same as the other protocols.
func (s *Service) DAV(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != davPrefix && !strings.HasPrefix(r.URL.Path, davPrefix+"/") {
			next.ServeHTTP(w, r)
			return
		}
		if !slices.ContainsFunc(s.snapshot().Shares, func(x Share) bool { return slices.Contains(x.Proto, webDAV) }) {
			http.NotFound(w, r)
			return
		}
		name, password, ok := r.BasicAuth()
		ip := auth.Visitor(r)
		var id int64
		err := auth.ErrLogin
		if ok {
			id, err = s.login.Verify(r.Context(), ip, name, password)
		} else if who, n, in := s.login.CookieUser(r); in {
			id, name, err = who, n, nil // already logged in on the web page in the browser
		} else if browser(r) {
			// a browser gets the web login page, and returns here after login
			http.Redirect(w, r, "/?oidc="+url.QueryEscape(r.URL.EscapedPath()), http.StatusFound)
			return
		}
		switch {
		case errors.Is(err, auth.ErrLogin):
			w.Header().Set("WWW-Authenticate", `Basic realm="YesNAS", charset="UTF-8"`)
			http.Error(w, i18n.R(r, err.Error()), http.StatusUnauthorized)
			return
		case errors.Is(err, auth.ErrLocked):
			http.Error(w, i18n.R(r, err.Error()), http.StatusTooManyRequests)
			return
		case errors.Is(err, auth.ErrRemote):
			http.Error(w, i18n.R(r, err.Error()), http.StatusForbidden)
			return
		}
		var t tree
		if err == nil {
			t, err = s.davShares(r.Context(), id)
		}
		if err != nil {
			slog.Error("webdav", "err", err)
			http.Error(w, i18n.R(r, "The database isn't available right now. Try again later."), http.StatusServiceUnavailable)
			return
		}
		if x, _ := t.find(strings.TrimPrefix(r.URL.Path, davPrefix)); x != nil {
			var done func()
			w, done = s.meter.track(w, r, x.id, name, ip)
			defer done()
		}
		t.serve(w, r, s.locks)
	})
}

func (t tree) serve(w http.ResponseWriter, r *http.Request, locks webdav.LockSystem) {
	if r.URL.Path == davPrefix {
		r.URL.Path += "/"
	}
	switch r.Method {
	case "GET", "HEAD", "OPTIONS":
	case "PROPFIND":
		if d := r.Header.Get("Depth"); d != "0" && d != "1" { // listing everything at once is too heavy
			r.Header.Set("Depth", "1")
		}
	case "PUT", "DELETE", "MKCOL", "COPY", "MOVE", "LOCK", "UNLOCK", "PROPPATCH":
		x, rest := t.find(strings.TrimPrefix(r.URL.Path, davPrefix))
		// copying out of a read-only share is fine; everything else needs write access
		if x == nil || rest == "." && r.Method != "LOCK" && r.Method != "UNLOCK" && r.Method != "PROPPATCH" || !x.write && r.Method != "COPY" {
			http.Error(w, i18n.R(r, "You don't have permission"), http.StatusForbidden)
			return
		}
		if r.Method == "MOVE" { // block it first, otherwise an overwrite would first delete the same-named file at the destination
			to, err := url.Parse(r.Header.Get("Destination"))
			if err != nil {
				http.Error(w, i18n.R(r, "Invalid address"), http.StatusBadRequest)
				return
			}
			if y, _ := t.find(strings.TrimPrefix(to.Path, davPrefix)); y != x {
				http.Error(w, i18n.R(r, "Can't move directly to another shared folder. Copy it first."), http.StatusForbidden)
				return
			}
		}
		if r.Header.Get("Content-Range") != "" { // writing only a part is not supported; handling it as usual would corrupt the file
			http.Error(w, i18n.R(r, "Content-Range isn't supported"), http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, i18n.R(r, "Not supported"), http.StatusMethodNotAllowed)
		return
	}
	// same URL as the admin page: web pages in shares can only be viewed and cannot run scripts
	w.Header().Set("Content-Security-Policy", "sandbox allow-downloads; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	if strings.EqualFold(path.Ext(r.URL.Path), ".pdf") { // the browser's PDF reader cannot open in the sandbox; scripts in a PDF cannot touch the web page
		w.Header().Del("Content-Security-Policy")
	}
	if (r.Method == "GET" || r.Method == "HEAD") && t.page(w, r) {
		return
	}
	r.Body = &slowBody{r.Body, http.NewResponseController(w)}
	(&webdav.Handler{Prefix: davPrefix, FileSystem: t, LockSystem: locks}).ServeHTTP(w, r)
}

// slowBody pushes the deadline back before each read: large files can take long to transfer, and a broken connection is given up after a minute.
type slowBody struct {
	io.ReadCloser
	rc *http.ResponseController
}

func (b *slowBody) Read(p []byte) (int, error) {
	_ = b.rc.SetReadDeadline(time.Now().Add(time.Minute))
	return b.ReadCloser.Read(p)
}

/* -- files -- */

// tree lists the accessible shares at the top level. Each share is opened with os.Root and does not follow links to the outside.
type tree []davShare

// find returns the share containing name and the relative path inside it; "." is the share itself.
func (t tree) find(name string) (*davShare, string) {
	top, rest, _ := strings.Cut(strings.TrimPrefix(path.Clean("/"+name), "/"), "/")
	for i := range t {
		if strings.EqualFold(t[i].name, top) {
			first, _, _ := strings.Cut(rest, "/")
			if t[i].whole && strings.EqualFold(first, snaps.Folder) || t[i].hidden(rest) {
				return nil, ""
			}
			if rest == "" {
				rest = "."
			}
			return &t[i], rest
		}
	}
	return nil, ""
}

// in opens the share containing name; write means the content inside will be modified.
func (t tree) in(name string, write bool) (*davShare, *os.Root, string, error) {
	x, rest := t.find(name)
	if x == nil {
		return nil, nil, "", fs.ErrNotExist
	}
	if write && (!x.write || rest == ".") {
		return nil, nil, "", errDenied
	}
	root, err := os.OpenRoot(x.path)
	return x, root, rest, err
}

func (t tree) Mkdir(_ context.Context, name string, _ os.FileMode) error {
	_, root, rest, err := t.in(name, true)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Mkdir(rest, 0o775)
}

func (t tree) OpenFile(_ context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	if path.Clean("/"+name) == "/" {
		return &top{list: t}, nil
	}
	write := flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0
	x, root, rest, err := t.in(name, write)
	if err != nil {
		return nil, err
	}
	root.Close()
	f, err := steady.With(x.path, func() (*os.File, error) {
		root, err := os.OpenRoot(x.path)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		// opening something like a pipe would wait forever
		return root.OpenFile(rest, flag|syscall.O_NONBLOCK, 0o664)
	})
	if err != nil {
		return nil, err
	}
	return &file{f, x, rest}, nil
}

func (t tree) Stat(_ context.Context, name string) (os.FileInfo, error) {
	if path.Clean("/"+name) == "/" {
		return info{name: "/"}, nil
	}
	x, root, rest, err := t.in(name, false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	i, err := root.Stat(rest)
	if err != nil {
		return nil, err
	}
	if rest == "." {
		return info{i, x.name}, nil
	}
	return info{i, i.Name()}, nil
}

func (t tree) Rename(_ context.Context, from, to string) error {
	x, a, src, err := t.in(from, true)
	if err != nil {
		return err
	}
	defer a.Close()
	y, b, dst, err := t.in(to, true)
	if err != nil {
		return err
	}
	defer b.Close()
	if x != y {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	return a.Rename(src, dst)
}

// RemoveAll moves files to the recycle bin first for shares with it on, the same one as SMB.
func (t tree) RemoveAll(_ context.Context, name string) error {
	x, root, rest, err := t.in(name, true)
	if err != nil {
		return err
	}
	defer root.Close()
	first, _, _ := strings.Cut(rest, "/")
	if !x.recycle || first == shares.RecycleBin || temporary(path.Base(rest)) {
		return root.RemoveAll(rest)
	}
	to := path.Join(shares.RecycleBin, rest)
	if err := root.MkdirAll(path.Dir(to), 0o775); err != nil {
		return err
	}
	ext := path.Ext(to)
	if strings.TrimSuffix(path.Base(to), ext) == "" {
		ext = ""
	}
	base := strings.TrimSuffix(to, ext)
	for i := 2; ; i++ {
		if _, err := root.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			break
		}
		to = base + " " + strconv.Itoa(i) + ext
	}
	if err := root.Rename(rest, to); err != nil {
		return err
	}
	// the recycle bin is cleaned by access time: counted from now. Folders use modification time
	now := time.Now()
	return fs.WalkDir(root.FS(), to, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || d.Type()&fs.ModeSymlink != 0:
		case d.IsDir():
			_ = root.Chtimes(p, now, now)
		default:
			_ = root.Chtimes(p, now, time.Time{})
		}
		return nil
	})
}

func temporary(name string) bool {
	return name == ".DS_Store" || strings.HasPrefix(name, "._") || strings.HasPrefix(name, "~$") || strings.HasSuffix(name, ".tmp")
}

type file struct {
	steady.File
	x    *davShare
	rest string
}

func (f *file) Stat() (os.FileInfo, error) {
	i, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return info{i, path.Base(f.rest)}, nil
}

// Readdir does not list snapshots or links pointing outside the share.
func (f *file) Readdir(n int) ([]os.FileInfo, error) {
	list, err := f.File.Readdir(n)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(f.x.path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := []os.FileInfo{}
	for _, i := range list {
		if f.x.whole && f.rest == "." && i.Name() == snaps.Folder || f.x.hidden(path.Join(f.rest, i.Name())) {
			continue
		}
		if i.Mode()&fs.ModeSymlink != 0 {
			if i, err = root.Stat(path.Join(f.rest, i.Name())); err != nil {
				continue
			}
		}
		if i.IsDir() || i.Mode().IsRegular() {
			out = append(out, info{i, i.Name()})
		}
	}
	return out, nil
}

// info is the top level when its FileInfo is nil.
type info struct {
	os.FileInfo
	name string
}

func (i info) Name() string { return i.name }
func (i info) Size() int64 {
	if i.FileInfo == nil {
		return 0
	}
	return i.FileInfo.Size()
}
func (i info) Mode() os.FileMode {
	if i.FileInfo == nil {
		return os.ModeDir | 0o555
	}
	return i.FileInfo.Mode()
}
func (i info) ModTime() time.Time {
	if i.FileInfo == nil {
		return time.Unix(0, 0)
	}
	return i.FileInfo.ModTime()
}
func (i info) IsDir() bool { return i.Mode().IsDir() }
func (i info) Sys() any    { return nil }

// ContentType looks only at the extension, so listing a folder does not open each file.
func (i info) ContentType(context.Context) (string, error) {
	if t := mime.TypeByExtension(path.Ext(i.name)); t != "" {
		return t, nil
	}
	return "application/octet-stream", nil
}

// top is the top level, listing the shares.
type top struct {
	list tree
	read bool
}

func (*top) Close() error                   { return nil }
func (*top) Read([]byte) (int, error)       { return 0, errDenied }
func (*top) Write([]byte) (int, error)      { return 0, errDenied }
func (*top) Seek(int64, int) (int64, error) { return 0, errDenied }
func (*top) Stat() (os.FileInfo, error)     { return info{name: "/"}, nil }
func (f *top) Readdir(int) ([]os.FileInfo, error) {
	out := []os.FileInfo{}
	if f.read {
		return out, io.EOF
	}
	f.read = true
	for _, x := range f.list {
		if i, err := os.Stat(x.path); err == nil {
			out = append(out, info{i, x.name})
		}
	}
	return out, nil
}
