package webapps

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"

	"yesnas/internal/files"
	"yesnas/internal/httpx"
)

// checkSource tells an app's server whether one of its users may read and change a folder, by the same rules as Files.
// Apps that read storage directly do it as root, so they must ask here first. There is no session: the app proves itself with
// the import token, so this is only answered on this machine.
func (s *Service) checkSource(w http.ResponseWriter, r *http.Request) {
	ctx, ok, err := r.Context(), false, error(nil)
	if s.fromApp(r) && s.ActAs != nil && s.Access != nil {
		ctx, ok, err = s.ActAs(ctx, r.Header.Get("X-On-Behalf-Of"))
	}
	if err != nil {
		slog.Error("web app folder check", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "Can't check the permission right now")
		return
	}
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "The app's token or the user isn't accepted")
		return
	}
	var in struct{ Path string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	out, err := s.Access(ctx, in.Path)
	switch {
	case errors.Is(err, files.ErrPath):
		httpx.Fail(w, http.StatusBadRequest, err.Error())
	case err != nil:
		httpx.Fail(w, http.StatusNotFound, err.Error())
	default:
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, out)
	}
}

// fromApp says the request comes from the app's own server: straight from this machine, not through a proxy, with the app's token.
func (s *Service) fromApp(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() || r.Header.Get("X-Forwarded-For") != "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.apps, func(a App) bool { return a.ID == r.PathValue("id") })
	return i >= 0 && s.apps[i].ImportToken != "" && subtle.ConstantTimeCompare([]byte(s.apps[i].ImportToken), []byte(r.Header.Get("X-Import-Token"))) == 1
}
