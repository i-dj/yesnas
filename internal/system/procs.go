package system

// Active processes: the list at the bottom of the General page. The root component judges risk; here it is adjusted by the user's "trust" and CPU is computed.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
	"yesnas/internal/procinfo"
	"yesnas/internal/storage"
)

const (
	clockTick = 100 // Linux USER_HZ, almost always 100
	trustKey  = "procs-trust"
)

type proc struct {
	procinfo.Proc
	CPU float64 `json:"cpu"` // percentage of the whole machine's CPU, 0–100
}

// each process's CPU time at the last read; subtracting two reads gives how much was used in between
var last struct {
	sync.Mutex
	at    time.Time
	ticks map[int]uint64
}

// readAll prefers the root component, which can judge risk; when the component is unavailable it reads by itself, without classifying
func readAll(ctx context.Context) []procinfo.Proc {
	if storage.HelperReady(ctx) {
		var out struct{ Procs []procinfo.Proc }
		if err := storage.AskHelper(ctx, "system/procs", []byte("{}"), &out); err == nil && out.Procs != nil {
			return out.Procs
		}
	}
	return procinfo.List(ctx, false)
}

// trusted are the programs the user clicked "Trust" on: file → SHA-256 at that time; if the file changes it no longer counts
func (s *Service) trusted(ctx context.Context) map[string]string {
	m := map[string]string{}
	_ = s.web.store.Load(ctx, trustKey, &m)
	return m
}

func (s *Service) getProcs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	last.Lock()
	defer last.Unlock()
	// on the first read, or after too long a gap, read once, wait a while and read again, so CPU can be computed
	if last.ticks == nil || time.Since(last.at) > 30*time.Second {
		last.ticks, last.at = map[int]uint64{}, time.Now()
		for _, p := range procinfo.List(ctx, false) {
			last.ticks[p.PID] = p.Ticks
		}
		time.Sleep(500 * time.Millisecond)
	}
	now := readAll(ctx)
	trust := s.trusted(ctx)
	span := time.Since(last.at).Seconds() * clockTick * float64(runtime.NumCPU())
	list := make([]proc, 0, len(now))
	ticks := make(map[int]uint64, len(now))
	for _, p := range now {
		ticks[p.PID] = p.Ticks
		x := proc{Proc: p}
		if before, ok := last.ticks[p.PID]; ok && p.Ticks >= before && span > 0 {
			x.CPU = float64(p.Ticks-before) / span * 100
		}
		switch {
		case p.PID == os.Getpid(): // the management web page itself: the program file changes with every update, so it is not recognized by hash
			x.Class, x.Why = procinfo.Normal, "YesNAS web admin"
		case aiProc(p.PID):
			x.Class, x.Why = procinfo.Normal, "YesNAS AI recognition"
		case p.Stop && p.Class != "":
			x.Class = "isolated"
		case p.Class != "" && p.Class != procinfo.Normal && p.Hash != "" && trust[p.Exe] == p.Hash:
			x.Class = "trusted"
		}
		list = append(list, x)
	}
	last.ticks, last.at = ticks, time.Now()
	if lang := i18n.Lang(r); lang == i18n.Zh {
		for i := range list {
			list[i].Why = i18n.T(lang, list[i].Why)
		}
	}
	httpx.JSON(w, list)
}

// aiProc is whether it is YesNAS's recognition service (a local Python program, not in the package).
func aiProc(pid int) bool {
	cg, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	return strings.Contains(string(cg), "/yesnas-ai.service")
}

type procAct struct {
	Exe  string `json:"exe"`
	Hash string `json:"hash"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

func readAct(w http.ResponseWriter, r *http.Request) (int, procAct, bool) {
	pid, err := strconv.Atoi(r.PathValue("pid"))
	var in procAct
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil || in.Exe == "" {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return 0, in, false
	}
	return pid, in, true
}

// trustProc trusts or untrusts a program file
func (s *Service) trustProc(w http.ResponseWriter, r *http.Request) {
	_, in, ok := readAct(w, r)
	if !ok {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	m := s.trusted(ctx)
	if in.On {
		if in.Hash == "" {
			httpx.Fail(w, http.StatusConflict, "Couldn't read this program file, so it can't be trusted")
			return
		}
		m[in.Exe] = in.Hash
	} else {
		delete(m, in.Exe)
	}
	if err := s.web.store.Save(ctx, trustKey, m); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, "Couldn't save")
		return
	}
	if in.On {
		s.rec.Record(events.Info, source, fmt.Sprintf("Trusted process %s (%s)", in.Name, in.Exe))
	} else {
		s.rec.Record(events.Info, source, fmt.Sprintf("Stopped trusting process %s (%s)", in.Name, in.Exe))
	}
	httpx.JSON(w, struct{}{})
}

// isolateProc isolates (suspends) or resumes a process, handed over to the root component
func (s *Service) isolateProc(w http.ResponseWriter, r *http.Request) {
	pid, in, ok := readAct(w, r)
	if !ok {
		return
	}
	if pid == os.Getpid() {
		httpx.Fail(w, http.StatusConflict, "This process can't be isolated")
		return
	}
	ctx := context.WithoutCancel(r.Context())
	if !storage.HelperReady(ctx) {
		httpx.Fail(w, http.StatusServiceUnavailable, "The system helper isn't running or needs an update: "+storage.SetupCommand())
		return
	}
	body, _ := json.Marshal(map[string]any{"pid": pid, "value": in.Exe, "on": in.On})
	if _, err := storage.CallHelper(ctx, "system/isolate", body); err != nil {
		msg := err.Error()
		if msg == "Unknown action" {
			msg = "The system helper needs an update: " + storage.SetupCommand()
		}
		httpx.Fail(w, http.StatusConflict, msg)
		return
	}
	format := "Isolated process %s (PID %d, %s)"
	if !in.On {
		format = "Released process %s from isolation (PID %d, %s)"
	}
	s.rec.Record(events.Warn, source, fmt.Sprintf(format, in.Name, pid, in.Exe))
	httpx.JSON(w, struct{}{})
}
