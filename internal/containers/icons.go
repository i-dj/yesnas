package containers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	iconSite  = "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/"
	iconFresh = 7 * 24 * time.Hour
	maxIcon   = 4 << 20
)

// icons looks up app icons in a public icon library, downloading once and storing them locally.
// It fetches the whole directory and compares locally first, so image names are never sent online.
type icons struct {
	mu    sync.Mutex
	dir   string
	list  map[string]string // name -> extension
	after time.Time         // no more attempts to update the directory before this
}

func newIcons() *icons {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return &icons{dir: filepath.Join(dir, "yesnas", "icons")}
}

// fetch returns the local file, downloading again if missing or too old; if the download fails, the old one keeps being used.
func (i *icons) fetch(ctx context.Context, name, path string, keep time.Duration) ([]byte, error) {
	file := filepath.Join(i.dir, name)
	old, err := os.ReadFile(file)
	if st, e := os.Stat(file); err == nil && e == nil && (keep == 0 || time.Since(st.ModTime()) < keep) {
		return old, nil
	}
	b, e := download(ctx, iconSite+path)
	if e != nil {
		return old, err
	}
	if os.MkdirAll(i.dir, 0o755) == nil {
		_ = os.WriteFile(file, b, 0o644)
	}
	return b, nil
}

func download(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxIcon+1))
	if len(b) > maxIcon {
		return nil, errors.New("too large")
	}
	return b, err
}

func (i *icons) find(ctx context.Context, image string) (b []byte, ext string, err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if time.Now().After(i.after) {
		i.after = time.Now().Add(10 * time.Minute)
		if b, err := i.fetch(ctx, "tree.json", "tree.json", iconFresh); err == nil {
			var tree struct{ SVG, PNG []string }
			if json.Unmarshal(b, &tree) == nil {
				i.list = map[string]string{}
				for _, l := range [][]string{tree.PNG, tree.SVG} { // use the SVG if there is one
					for _, n := range l {
						ext := filepath.Ext(n)
						i.list[strings.TrimSuffix(n, ext)] = ext
					}
				}
				i.after = time.Now().Add(24 * time.Hour)
			}
		}
	}
	for _, n := range iconNames(image) {
		if i.list[n+"-light"] != "" { // for dark backgrounds
			n += "-light"
		}
		if ext := i.list[n]; ext == ".svg" || ext == ".png" {
			b, err := i.fetch(ctx, n+ext, ext[1:]+"/"+n+ext, 0)
			return b, ext, err
		}
	}
	return nil, "", os.ErrNotExist
}

var (
	vague  = []string{"server", "manager", "app", "web", "api", "latest", "frontend", "backend", "core", "main", "worker", "library", "linuxserver", "docker", "client", "db", "database"}
	suffix = []string{"-server", "-docker", "-app", "-web", "-ce", "-oss", "-alpine", "-ui", "server", "team", "app", "hq"}
)

// iconNames are the icon names an image may correspond to: first the image name, then the author.
func iconNames(image string) (out []string) {
	image, _, _ = strings.Cut(strings.ToLower(image), "@")
	repo, _ := split(image)
	seg := strings.Split(repo, "/")
	for k := len(seg) - 1; k >= 0 && k >= len(seg)-2; k-- {
		if k == 0 && len(seg) > 1 && strings.ContainsAny(seg[k], ".:") {
			break // registry address
		}
		n := strings.NewReplacer("_", "-", ".", "-").Replace(seg[k])
		for _, x := range append([]string{""}, suffix...) {
			if s, ok := strings.CutSuffix(n, x); ok && len(s) > 1 && !slices.Contains(vague, s) && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

func (s *Service) icon(w http.ResponseWriter, r *http.Request) {
	image := r.URL.Query().Get("image")
	h := w.Header()
	if !validRef.MatchString(image) {
		http.NotFound(w, r)
		return
	}
	b, ext, err := s.icons.find(r.Context(), image)
	if err != nil || len(b) == 0 {
		h.Set("Cache-Control", "private, max-age=3600")
		w.WriteHeader(http.StatusNotFound)
		return
	}
	h.Set("Cache-Control", "private, max-age=604800")
	h.Set("X-Content-Type-Options", "nosniff")
	// an SVG from the internet must not be able to run scripts even when opened directly
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	h.Set("Content-Type", map[string]string{".svg": "image/svg+xml", ".png": "image/png"}[ext])
	_, _ = w.Write(b)
}
