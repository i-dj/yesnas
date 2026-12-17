package system

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"yesnas/internal/httpx"
	"yesnas/internal/update"
)

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// report takes a problem seen in the browser (a page that doesn't exist or an error, in YesNAS or an embedded app) or what a person wrote, for the release center.
// It answers right away; sending happens in the background, later when the network is down.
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
	bad := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in) != nil
	in.Message = strings.TrimSpace(in.Message)
	if bad || in.Message == "" || !slices.Contains([]string{"404", "error", "feedback"}, in.Kind) {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	s.reports.Add(update.Feedback{
		App: in.App, Version: cut(in.Version, 40), Kind: in.Kind, Status: in.Status,
		Message: cut(in.Message, 1000), Detail: cut(in.Detail, 5000), URL: cut(in.URL, 1000),
		User: s.login.Me(r), UserAgent: cut(r.UserAgent(), 300),
	})
	httpx.Accepted(w, struct{}{})
}

// canReport says whether the release center can be reached; the menu leaves out feedback when it can't.
func (s *Service) canReport(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, struct {
		Online bool `json:"online"`
	}{s.reach.Online(r.Context())})
}
