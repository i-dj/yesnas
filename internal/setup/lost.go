package setup

import (
	"bufio"
	"net/http"
	"os"
	"strings"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/storage"
)

// lostView says why the system saved on a pool didn't start: the boot drive's settings name a pool and a folder,
// and either the pool isn't connected or the saved system is no longer in it.
type lostView struct {
	Pool   string `json:"pool"`
	Name   string `json:"name,omitempty"` // the pool's name when it is connected
	Here   bool   `json:"here"`           // the pool is connected; then the saved system in it is gone
	Others int    `json:"others"`         // other drives with YesNAS installed: the computer may have started an older one
}

// bootConfig is the boot drive's config.ini; with toram /run/live/medium is a copy of it in memory.
const bootConfig = "/run/live/medium/config.ini"

// savedAt reads the pool the boot drive's settings start the system from.
func savedAt() string {
	f, err := os.Open(bootConfig)
	if err != nil {
		return ""
	}
	defer f.Close()
	section, pool := "", ""
	for sc := bufio.NewScanner(f); sc.Scan(); {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[] ")
		} else if k, v, ok := strings.Cut(line, "="); ok && section == "persistence" && strings.TrimSpace(k) == "filesystem_uuid" {
			pool = strings.ToLower(strings.TrimSpace(v))
		}
	}
	return pool
}

// lost is set only when the system was saved on a pool but didn't start from it.
func (s *Service) lost(pools []storage.Pool, others int) *lostView {
	if s.live() != "unavailable" {
		return nil
	}
	v := &lostView{Pool: savedAt(), Others: others}
	for _, p := range pools {
		if v.Pool != "" && p.ID == v.Pool {
			v.Name, v.Here = p.Name, true
		}
	}
	return v
}

// restart is for the page that says the saved system wasn't found: after checking the drives, start again. Before any account exists, like the wizard itself.
func (s *Service) restart(w http.ResponseWriter, r *http.Request) {
	if s.live() != "unavailable" {
		httpx.Fail(w, http.StatusForbidden, "Already set up")
		return
	}
	if _, err := storage.CallHelper(r.Context(), "system/reboot", []byte("{}")); err != nil {
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	s.rec.Record(events.Info, source, "Restart requested from the setup page")
	httpx.JSON(w, map[string]bool{"ok": true})
}
