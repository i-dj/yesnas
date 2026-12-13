package search

import (
	"bytes"
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// The recognition service's Python code ships inside this program, so the USB image and online updates carry it.
// It is written out next to the service's runtime environment and run from there.
//
//go:embed yesnas_ai/*.py
var pyCode embed.FS

// codeDir is the folder the recognition service runs in; its code is in yesnas_ai under it.
func codeDir() string { return filepath.Join(home(), "code") }

// putCode writes out this version's code; changed tells whether any file differed.
func putCode() (changed bool, err error) {
	dir := filepath.Join(codeDir(), "yesnas_ai")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	keep := map[string]bool{}
	err = fs.WalkDir(pyCode, "yesnas_ai", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := pyCode.ReadFile(p)
		if err != nil {
			return err
		}
		keep[d.Name()] = true
		name := filepath.Join(dir, d.Name())
		if old, err := os.ReadFile(name); err == nil && bytes.Equal(old, data) {
			return nil
		}
		changed = true
		if err := os.WriteFile(name+".new", data, 0o644); err != nil {
			return err
		}
		return os.Rename(name+".new", name)
	})
	if err != nil {
		return changed, err
	}
	// files of an older version that this one no longer has
	have, _ := os.ReadDir(dir)
	for _, e := range have {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".py") && !keep[e.Name()] {
			changed = true
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return changed, nil
}

// updateCode puts this version's code and libraries in place when the program starts, and restarts a running recognition service
// when either changed, such as after an update.
func (s *Service) updateCode(ctx context.Context) {
	if !s.installed() {
		return
	}
	libs := s.topUp(ctx)
	changed, err := putCode()
	if err != nil {
		slog.Warn("recognition service code", "err", err)
		return
	}
	old, _ := os.ReadFile(unitFile())
	if !changed && !libs && strings.Contains(string(old), "WorkingDirectory="+codeDir()+"\n") {
		return
	}
	if err := s.writeUnit(ctx, s.prefs()); err != nil {
		slog.Warn("recognition service code", "err", err)
		return
	}
	// only when it runs: a service turned off stays off
	if out, err := userctl(ctx, "try-restart", unit); err != nil {
		slog.Warn("recognition service code", "err", out)
	}
}
