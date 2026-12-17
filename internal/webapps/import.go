package webapps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/auth"
	"yesnas/internal/files"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

// source is the feature these tasks are listed under
const source = "Files"

// Jobs registers background tasks.
type Jobs interface {
	BeginReport(source, name, detail string) (id int64, step func(pct float64, detail string), end func(error))
}

// media are the files worth offering to a photo app; the app itself decides which of them it takes
var media = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|hei[cf]|avif|jxl|bmp|tiff?|dng|arw|cr[23]|nef|raf|rw2|orf|pef|srw|raw|mp4|m4v|mov|3gp|3g2|mkv|avi|webm|mpe?g|mts|m2ts|wmv)$`)

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// after this many files in a row that failed because the app doesn't answer or has a problem, the import stops
const giveUp = 4

var (
	errStopped = errors.New("YesNAS was restarted midway. Import the folder again to continue")
	errPart    = errors.New("Import the folder again to retry the rest")
	errTrouble = errors.New("The app keeps reporting a problem. Try again later")
)

// importFolder copies the photos and videos in a folder the user may read into an app, in the background.
// YesNAS reads the files and the app only receives them, so the app needs no access to the storage.
func (s *Service) importFolder(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path, Album string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil || in.Album != "" && !uuid.MatchString(in.Album) {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	s.mu.Lock()
	i := slices.IndexFunc(s.apps, func(a App) bool { return a.ID == r.PathValue("id") })
	var app App
	if i >= 0 {
		app = s.apps[i]
	}
	s.mu.Unlock()
	user := auth.Name(r.Context())
	switch {
	case i < 0:
		httpx.Fail(w, http.StatusNotFound, "This app isn't set up")
		return
	case app.ImportToken == "" || user == "" || s.Open == nil || s.Jobs == nil:
		httpx.Fail(w, http.StatusConflict, "This app can't import from the NAS yet")
		return
	}
	dir, err := s.Open(r.Context(), in.Path)
	var denied files.Denied
	switch {
	case errors.As(err, &denied):
		httpx.Fail(w, http.StatusForbidden, denied.Error())
		return
	case err != nil:
		httpx.Fail(w, http.StatusNotFound, err.Error())
		return
	}
	key := strings.Join([]string{app.ID, user, dir.Path, in.Album}, "\x00")
	s.mu.Lock()
	twice := s.running[key]
	if !twice {
		s.running[key] = true
	}
	s.mu.Unlock()
	if twice {
		dir.Close()
		httpx.Fail(w, http.StatusConflict, "This folder is already being imported")
		return
	}

	id, step, end := s.Jobs.BeginReport(source, "Import "+filepath.Base(dir.Path)+" into "+app.Name, "Counting files…")
	// goes on after this request ends, and stops with the program
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	stop := context.AfterFunc(s.ctx, cancel)
	go func() {
		defer func() {
			stop()
			cancel()
			dir.Close()
			s.mu.Lock()
			delete(s.running, key)
			s.mu.Unlock()
		}()
		end(s.copyIn(ctx, sender{app.Upstream, app.ImportToken, user, in.Album}, dir, step))
	}()
	httpx.Accepted(w, map[string]string{"task": strconv.FormatInt(id, 10)})
}

type folder interface {
	Walk(ctx context.Context, each func(name string, size int64)) (unread int, err error)
	Open(name string) (*os.File, fs.FileInfo, error)
}

// tally is the result of an import
type tally struct{ added, had, skipped, failed, unread int }

func (t tally) String() string {
	out := []string{fmt.Sprintf("%d imported", t.added)}
	for _, x := range []struct {
		n    int
		text string
	}{{t.had, "%d already in the library"}, {t.skipped, "%d skipped"}, {t.failed, "%d failed"}, {t.unread, "unopened folders: %d"}} {
		if x.n > 0 {
			out = append(out, fmt.Sprintf(x.text, x.n))
		}
	}
	return strings.Join(out, ", ")
}

// but is why the import didn't finish, after what it did: the web page shows only the error of a failed task
func (t tally) but(err error) error {
	if t.added+t.had == 0 {
		return err
	}
	return fmt.Errorf("%s. %w", t, err)
}

// copyIn sends everything in dir to the app, one file after another. The task's description ends as the summary.
func (s *Service) copyIn(ctx context.Context, to sender, dir folder, step func(pct float64, detail string)) (err error) {
	type item struct {
		name string
		size int64
	}
	var list []item
	var total int64
	var t tally
	t.unread, err = dir.Walk(ctx, func(name string, size int64) {
		if !media.MatchString(name) || size == 0 {
			t.skipped++
			return
		}
		list = append(list, item{name, size})
		total += size
	})
	if ctx.Err() != nil {
		return errStopped
	}
	if err != nil {
		return err
	}
	if len(list) == 0 {
		step(100, t.String())
		return errors.New("No photos or videos in this folder")
	}

	// one import at a time per program, so several people importing don't slow each other and the app down
	select {
	case s.turn <- struct{}{}:
	default:
		step(0, "Waiting for another import to finish")
		select {
		case s.turn <- struct{}{}:
		case <-ctx.Done():
			return errStopped
		}
	}
	defer func() { <-s.turn }()

	var past int64 // bytes of the files already dealt with
	var last time.Time
	pct, bad := 0.0, 0
	for i, f := range list {
		show := func(sent int64) {
			if now := time.Now(); now.Sub(last) >= time.Second {
				last = now
				pct = min(99, float64(past+sent)/float64(total)*100)
				step(pct, fmt.Sprintf("%s / %s files", i18n.Thousands(i), i18n.Thousands(len(list))))
			}
		}
		show(0)
		dup, err := sendFile(ctx, to, dir, f.name, show)
		past += f.size
		if ctx.Err() != nil {
			err = errStopped
		}
		switch {
		case errors.Is(err, errStopped) || errors.Is(err, errRefused) || errors.Is(err, errFull): // no use going on
			step(pct, t.String())
			return t.but(err)
		case errors.Is(err, errUnsupported):
			t.skipped++
		case err != nil:
			t.failed++
			slog.Warn("import into app", "file", f.name, "err", err)
		case dup:
			t.had++
		default:
			t.added++
		}
		if !errors.As(err, new(temporary)) {
			bad = 0
		} else if bad++; bad == giveUp {
			step(pct, t.String())
			if errors.Is(err, errDown) {
				return t.but(errDown)
			}
			return t.but(errTrouble)
		}
	}
	step(100, t.String())
	switch {
	case t.failed+t.unread == 0:
		return nil
	case t.added+t.had == 0:
		return errors.New("None of the files could be imported")
	default:
		return t.but(errPart)
	}
}

func sendFile(ctx context.Context, to sender, dir folder, name string, moved func(int64)) (dup bool, err error) {
	f, st, err := dir.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()
	return to.send(ctx, file{path.Base(name), st.Size(), st.ModTime(), f}, moved)
}
