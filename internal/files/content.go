package files

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Everywhere is all the locations that can be opened in the file manager.
func (s *Service) Everywhere() []Place { return s.places() }

// Content is the text in a text or Office document, used for search.
func (s *Service) Content(path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".docx", ".xlsx", ".pptx":
	default:
		t, err := readText(path)
		return t.Text, err
	}
	blocks, _, err := readOffice(path)
	var b strings.Builder
	for _, x := range blocks {
		for _, r := range x.Runs {
			b.WriteString(r.Text)
		}
		for _, row := range x.Rows {
			b.WriteString(strings.Join(row, " ") + "\n")
		}
		b.WriteByte('\n')
	}
	return b.String(), err
}

// Picture is one frame of an image or video, shrunk to a JPEG, not cached.
func (s *Service) Picture(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	fit := resize(ctx, path, 1440)
	shot := func(seek ...string) ([]byte, error) {
		args := append([]string{"-n10", "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe", "-threads", "2"}, seek...)
		args = append(append(args, "-i", "file:"+path), fit...)
		args = append(args, "-frames:v", "1", "-q:v", "3", "-f", "mjpeg", "pipe:1")
		b, err := exec.CommandContext(ctx, "nice", args...).Output()
		if err != nil {
			return nil, fmt.Errorf("ffmpeg: %w", err)
		}
		if len(b) == 0 {
			return nil, errors.New("No image")
		}
		return b, nil
	}
	if videoExt.MatchString(path) {
		if b, err := shot("-ss", "5"); err == nil {
			return b, nil
		}
	}
	return shot()
}
