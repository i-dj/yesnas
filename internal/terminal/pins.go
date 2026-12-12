package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"yesnas/internal/httpx"
)

const (
	pinsKey = "terminal.pins"
	maxPins = 50
	maxPin  = 4096
)

// Prefs saves pinned commands, visible from another device too.
type Prefs interface {
	Load(ctx context.Context, key string, v any) error
	Save(ctx context.Context, key string, v any) error
}

func pinned(list []string, cmd string, on bool) ([]string, error) {
	list = slices.DeleteFunc(slices.Clone(list), func(x string) bool { return x == cmd })
	if !on {
		return list, nil
	}
	if strings.TrimSpace(cmd) == "" || len(cmd) > maxPin {
		return nil, errors.New("This command can't be pinned")
	}
	if len(list) >= maxPins {
		return nil, errors.New("You can pin up to 50 commands")
	}
	return append(list, cmd), nil
}

func (s *Service) pinRoutes(mux *http.ServeMux) {
	load := func(w http.ResponseWriter, r *http.Request) ([]string, bool) {
		list := []string{}
		if err := s.prefs.Load(r.Context(), pinsKey, &list); err != nil {
			slog.Warn("terminal pins", "err", err)
			httpx.Fail(w, http.StatusInternalServerError, "Couldn't read pinned commands")
			return nil, false
		}
		return list, true
	}
	mux.HandleFunc("GET /api/v1/terminal/pins", func(w http.ResponseWriter, r *http.Request) {
		if list, ok := load(w, r); ok {
			httpx.JSON(w, list)
		}
	})
	mux.HandleFunc("POST /api/v1/terminal/pins", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Cmd string `json:"cmd"`
			On  bool   `json:"on"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q) != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		s.pins.Lock()
		defer s.pins.Unlock()
		list, ok := load(w, r)
		if !ok {
			return
		}
		list, err := pinned(list, q.Cmd, q.On)
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		if err := s.prefs.Save(r.Context(), pinsKey, list); err != nil {
			slog.Warn("terminal pins", "err", err)
			httpx.Fail(w, http.StatusInternalServerError, "Couldn't save")
			return
		}
		httpx.JSON(w, list)
	})
}
