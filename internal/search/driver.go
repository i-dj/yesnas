package search

import (
	"context"
	"net/http"

	"yesnas/internal/gpu"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
	"yesnas/internal/storage"
)

// driverView is the graphics card driver that can be downloaded for recognition, and how far installing it is.
type driverView struct {
	Card string `json:"card"` // nvidia or intel
	Size int    `json:"size"` // about how much it downloads, MB
	Kept bool   `json:"kept"` // false on a USB-stick system that isn't saved: the driver would be gone after a restart
	gpu.Progress
}

// driver is the state of the graphics card driver; nil when there is no card for it or it already works.
// Once a driver works, the recognition service is reinstalled with the ONNX Runtime for the card.
func (s *Service) driver(r *http.Request) *driverView {
	card := gpu.Card()
	if card == "" {
		return nil
	}
	var p gpu.Progress
	if err := storage.AskHelper(r.Context(), "gpu/progress", []byte("{}"), &p); err != nil {
		p = gpu.Progress{}
	}
	g := detect()
	ai := s.prefs()
	s.mu.Lock()
	busy := s.inst.Busy
	s.mu.Unlock()
	if !p.Busy && g.Hint == "" && ai.Pkg != g.Pkg && (ai.Pkg != "" || p.Done) && !busy {
		s.mu.Lock()
		s.inst = setupState{Busy: true, Pct: 1, Step: "Switching to the graphics card"}
		s.mu.Unlock()
		go s.install(ai)
	}
	if g.Hint == "" && !p.Busy && !p.Restart && p.Error == "" {
		return nil
	}
	p.Step, p.Error = i18n.R(r, p.Step), i18n.R(r, p.Error)
	return &driverView{Card: card, Size: gpu.Size[card], Kept: gpu.Kept(), Progress: p}
}

// installDriver asks the helper to download and install the driver for this machine's graphics card.
func (s *Service) installDriver(w http.ResponseWriter, r *http.Request) {
	var p gpu.Progress
	if err := storage.AskHelper(context.WithoutCancel(r.Context()), "gpu/install", []byte("{}"), &p); err != nil {
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	s.note("Started installing the graphics driver")
	httpx.JSON(w, p)
}
