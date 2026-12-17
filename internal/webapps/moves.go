package webapps

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"yesnas/internal/i18n"
)

// The Photos app moves a photo folder itself, since it has to keep its library pointing at the files. While it does, the
// move is listed with YesNAS's background tasks.

type movingSource struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"host_path"`
	Move  *struct {
		Files int64  `json:"files"`
		Of    int64  `json:"files_total"`
		Bytes int64  `json:"bytes"`
		Size  int64  `json:"bytes_total"`
		Stop  bool   `json:"paused"`
		Error string `json:"error"`
	} `json:"move"`
}

const (
	moveEvery = 2 * time.Second
	moveLost  = 5 * time.Minute // the app may be restarting
)

// followMoves starts a task for each move in the app's reply, one source or a list of them, that has none yet.
func (s *Service) followMoves(app App, user string, reply []byte) {
	if s.Jobs == nil {
		return
	}
	var list []movingSource
	if json.Unmarshal(reply, &list) != nil {
		var one movingSource
		if json.Unmarshal(reply, &one) != nil {
			return
		}
		list = []movingSource{one}
	}
	for _, m := range list {
		if m.ID == "" || m.Move == nil || m.Move.Stop {
			continue
		}
		key := strings.Join([]string{"move", app.ID, user, m.ID}, "\x00")
		s.mu.Lock()
		twice := s.running[key]
		if !twice {
			s.running[key] = true
		}
		s.mu.Unlock()
		if twice {
			continue
		}
		_, step, end := s.Jobs.BeginReport(source, "Move "+m.Label, "To "+filepath.Dir(m.Path))
		go func() {
			end(s.followMove(s.ctx, app, user, m.ID, step, moveEvery))
			s.mu.Lock()
			delete(s.running, key)
			s.mu.Unlock()
		}()
	}
}

func (s *Service) followMove(ctx context.Context, app App, user, id string, step func(pct float64, detail string), every time.Duration) error {
	seen := time.Now()
	for {
		out, err := ask(ctx, app, user, "GET", "sources", nil)
		var list []movingSource
		if err == nil {
			err = json.Unmarshal(out, &list)
		}
		switch {
		case ctx.Err() != nil:
			return errStopped
		case err == nil:
			seen = time.Now()
		case time.Since(seen) > moveLost:
			return errors.New("This app isn't running")
		}
		if err == nil {
			var now *movingSource
			for i := range list {
				if list[i].ID == id {
					now = &list[i]
				}
			}
			switch {
			case now == nil || now.Move == nil:
				return nil
			case now.Move.Error != "":
				return errors.New(i18n.Back(now.Move.Error))
			case now.Move.Of > 0:
				text := fmt.Sprintf("%d / %d files", now.Move.Files, now.Move.Of)
				if now.Move.Stop {
					text = "Paused"
				}
				step(100*float64(now.Move.Bytes)/float64(cmp.Or(now.Move.Size, 1)), text)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}
