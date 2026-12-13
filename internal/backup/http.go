package backup

import (
	"encoding/json"
	"net/http"

	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

func (s *Service) Routes(mux *http.ServeMux) {
	handle := func(pattern string, f func(r *http.Request, body *json.Decoder) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := f(r, json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))); err != nil {
				httpx.Fail(w, http.StatusConflict, err.Error())
				return
			}
			httpx.JSON(w, struct{}{})
		})
	}
	handle("POST /api/v1/backups", func(r *http.Request, b *json.Decoder) error {
		var j Job
		if err := b.Decode(&j); err != nil {
			return err
		}
		return s.put(j, i18n.Lang(r))
	})
	handle("DELETE /api/v1/backups/{id}", func(r *http.Request, _ *json.Decoder) error { return s.remove(r.PathValue("id")) })
	handle("POST /api/v1/backups/{id}/run", func(r *http.Request, _ *json.Decoder) error {
		return s.start(r.PathValue("id"), r.URL.Query().Get("vol"))
	})
	handle("POST /api/v1/backups/{id}/stop", func(r *http.Request, _ *json.Decoder) error {
		s.stop(r.PathValue("id"))
		return nil
	})
	handle("POST /api/v1/backups/{id}/pause", func(r *http.Request, _ *json.Decoder) error {
		return s.pause(r.PathValue("id"), r.URL.Query().Get("on") == "1")
	})
	handle("POST /api/v1/backups/{id}/restore", func(r *http.Request, b *json.Decoder) error {
		var q struct {
			Vol  string
			Ver  int64
			What []string
			Dir  string
		}
		if err := b.Decode(&q); err != nil {
			return err
		}
		return s.restore(r.PathValue("id"), q.Vol, q.Ver, q.What, q.Dir)
	})
}
