package system

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"yesnas/internal/httpx"
	"yesnas/internal/update"
)

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// report passes a problem seen in the browser on to the release center: a page that doesn't exist or an error, in YesNAS or an embedded app.
func (s *Service) report(w http.ResponseWriter, r *http.Request) {
	var in struct {
		App     string `json:"app"` // an embedded app
		Version string `json:"version"`
		Kind    string `json:"kind"`
		Message string `json:"message"`
		Detail  string `json:"detail"`
		URL     string `json:"url"`
		Status  int    `json:"status"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in) != nil || in.Message == "" || in.Kind != "404" && in.Kind != "error" {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	f := update.Feedback{
		App: in.App, Version: cut(in.Version, 40), Kind: in.Kind, Status: in.Status,
		Message: cut(in.Message, 1000), Detail: cut(in.Detail, 5000), URL: cut(in.URL, 1000),
		User: s.login.Me(r), UserAgent: cut(r.UserAgent(), 300),
	}
	go func() {
		if err := s.reports.Send(context.Background(), f); err != nil {
			slog.Info("report a problem", "err", err)
		}
	}()
	httpx.Accepted(w, struct{}{})
}
