package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"yesnas/internal/httpx"
)

// KeepChoices are the numbers of days logs can be kept, offered in Settings.
var KeepChoices = []int{7, 30, 90, 180, 365}

func (s *Service) loadKeep(ctx context.Context) {
	days := keepDays
	if s.Prefs != nil {
		if err := s.Prefs.Load(ctx, keepKey, &days); err != nil {
			slog.Warn("load log retention", "err", err)
		}
	}
	if !slices.Contains(KeepChoices, days) {
		days = keepDays
	}
	s.keep.Store(int64(days))
}

// keepRoutes reads and changes how many days logs are kept. Shortening deletes older logs right away,
// so changing it needs the same permission as clearing the logs (see "retention" in auth).
func (s *Service) keepRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/events/retention", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, map[string]any{"days": s.keep.Load(), "choices": KeepChoices})
	})
	mux.HandleFunc("POST /api/v1/events/retention", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Days int }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&q) != nil || !slices.Contains(KeepChoices, q.Days) {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		if s.Prefs != nil {
			if err := s.Prefs.Save(r.Context(), keepKey, q.Days); err != nil {
				slog.Error("save log retention", "err", err)
				httpx.Fail(w, http.StatusInternalServerError, "Couldn't save")
				return
			}
		}
		if old := s.keep.Swap(int64(q.Days)); old != int64(q.Days) {
			s.Record(Info, "System", fmt.Sprintf("Logs are now kept for %d days", q.Days))
			if int64(q.Days) < old {
				select {
				case s.prune <- struct{}{}:
				default:
				}
			}
		}
		httpx.JSON(w, map[string]any{"days": q.Days, "choices": KeepChoices})
	})
}
