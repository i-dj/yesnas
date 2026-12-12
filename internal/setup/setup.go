// Package setup is the wizard for the first use of the USB-stick system: choose how to run and where to save, then install the system.
package setup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
	"yesnas/internal/pools"
	"yesnas/internal/storage"
)

const source = "System"

type Recorder interface {
	Record(level events.Level, source, msg string)
}

type Service struct {
	fresh func(context.Context) bool // no account yet
	live  func() string              // system.LiveStorage
	disks *storage.Service
	rec   Recorder
	ask   func(ctx context.Context, action string, body []byte, out any) error

	mu  sync.Mutex
	job *job
}

func New(fresh func(context.Context) bool, live func() string, disks *storage.Service, rec Recorder) *Service {
	return &Service{fresh: fresh, live: live, disks: disks, rec: rec, ask: storage.AskHelper}
}

func (s *Service) Run(context.Context) error { return nil }

func (s *Service) Routes(mux *http.ServeMux) {
	// no login needed for this: it is hidden once an account exists
	mux.HandleFunc("GET /api/v1/auth/wizard", func(w http.ResponseWriter, r *http.Request) {
		if !s.open() || !s.fresh(r.Context()) {
			httpx.Fail(w, http.StatusForbidden, "Already set up")
			return
		}
		s.info(w, r)
	})
	// everything else is for administrators only
	mux.HandleFunc("GET /api/v1/setup/info", s.info)
	mux.HandleFunc("GET /api/v1/setup", s.status)
	mux.HandleFunc("POST /api/v1/setup", s.start)
}

// open means setup is possible: it is a USB-stick system and changes are still only in memory.
func (s *Service) open() bool {
	st := s.live()
	return st == "temporary" || st == "unavailable"
}

// Active means setup is in progress, failed, or done and waiting for a restart.
func (s *Service) Active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job != nil
}

type disk struct {
	storage.Disk
	Install bool `json:"install"` // the system can be installed here
	Used    bool `json:"used"`    // has content; must be cleared before it can be used to create a storage pool
}

// info is the drives and storage pools that can be chosen.
func (s *Service) info(w http.ResponseWriter, r *http.Request) {
	l := s.disks.Layout()
	tree, err := storage.ReadBlocks(r.Context())
	if l == nil || err != nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "Still reading the drives. Try again shortly.")
		return
	}
	boot, usb := storage.BootDisk(tree)
	out := struct {
		Disks []disk         `json:"disks"`
		Pools []storage.Pool `json:"pools"`
		Parts []storage.Disk `json:"parts"` // drives used by existing storage pools, so people can tell which pool it is
		USB   bool           `json:"usb"`   // booted from a USB stick, which is still plugged in
		Spare uint64         `json:"spare"` // unused space on the USB stick
		Mem   uint64         `json:"mem"`
	}{Disks: []disk{}, Pools: []storage.Pool{}, Parts: []storage.Disk{}, USB: usb, Mem: memory()}
	if usb {
		out.Spare = boot.Spare()
	}
	now := storage.LayoutIn(i18n.Lang(r), *l)
	for _, d := range now.Disks {
		at := slices.IndexFunc(tree, func(b storage.Block) bool { return b.Kname == d.ID })
		if at < 0 || usb && d.ID == boot.Kname {
			continue
		}
		x := disk{Disk: d, Install: tree[at].Installable(tree), Used: !d.Empty && (d.Old != nil || tree[at].Unused(tree))}
		if x.Install || x.Used || d.Empty {
			out.Disks = append(out.Disks, x)
		}
	}
	for _, p := range now.Pools {
		if p.FS == "btrfs" && !p.Enc && !p.System {
			out.Pools = append(out.Pools, p)
			for _, d := range now.Disks {
				if slices.Contains(p.Disks, d.ID) {
					out.Parts = append(out.Parts, d)
				}
			}
		}
	}
	httpx.JSON(w, out)
}

func memory() uint64 {
	b, _ := os.ReadFile("/proc/meminfo")
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "MemTotal:" {
			n, _ := strconv.ParseUint(f[1], 10, 64)
			return n * 1024
		}
	}
	return 0
}

// choice is what was chosen in the wizard.
type choice struct {
	Mode  string   `json:"mode"`  // disk installs to an internal drive; memory and usb run from memory or the USB stick
	Disk  string   `json:"disk"`  // which drive to install to
	Where string   `json:"where"` // where the system is kept: stick is the spare space on the USB stick, pool is an existing storage pool, new creates a new one
	Pool  string   `json:"pool"`
	Name  string   `json:"name"` // the new storage pool
	Level string   `json:"level"`
	Disks []string `json:"disks"`
}

func (c choice) check() error {
	switch c.Mode {
	case "disk":
		if c.Disk == "" {
			return errors.New("Choose a drive")
		}
		return nil
	case "memory", "usb":
		if c.Where == "stick" || c.Where == "pool" && c.Pool != "" || c.Where == "new" && len(c.Disks) > 0 {
			return nil
		}
		return errors.New("Choose where to keep the system")
	}
	return errors.New("Unknown run mode")
}

// The steps to do one by one; the web page shows them by name.
func (c choice) steps() []string {
	switch {
	case c.Mode == "disk":
		return []string{"prepare", "copy", "save"}
	case c.Where == "pool":
		return []string{"mode", "save"}
	}
	return []string{"mode", "pool", "save"}
}

type job struct {
	Mode  string   `json:"mode"`
	Steps []string `json:"steps"`
	Step  int      `json:"step"` // which step is running, counting from 0
	Pct   float64  `json:"pct"`  // how much of this step is done; 0 when unknown
	Done  bool     `json:"done"`
	Error string   `json:"error,omitempty"`
}

func (s *Service) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var out *job
	if s.job != nil {
		j := *s.job
		out = &j
	}
	s.mu.Unlock()
	if out == nil {
		httpx.JSON(w, job{Steps: []string{}})
		return
	}
	out.Error = i18n.T(i18n.Lang(r), out.Error)
	if out.Mode == "disk" && !out.Done && out.Error == "" {
		// the root component installs the system in one go; watch how much it has copied
		if b, err := os.ReadFile(pools.ProgressFile); err == nil {
			pct, _ := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			if out.Step, out.Pct = 1, pct; pct >= 100 {
				out.Step, out.Pct = 2, 0
			}
		}
	}
	httpx.JSON(w, out)
}

func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	var c choice
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&c); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := c.check(); err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.open() {
		httpx.Fail(w, http.StatusConflict, "Already set up")
		return
	}
	if !storage.HelperReady(r.Context()) {
		httpx.Fail(w, http.StatusServiceUnavailable, "The storage component isn't running. Try again shortly.")
		return
	}
	s.mu.Lock()
	if s.job != nil && s.job.Error == "" {
		s.mu.Unlock()
		httpx.Fail(w, http.StatusConflict, "Setup is already running")
		return
	}
	s.job = &job{Mode: c.Mode, Steps: c.steps()}
	s.mu.Unlock()
	go func() {
		err := s.do(context.Background(), c)
		s.disks.Poke()
		s.mu.Lock()
		if err != nil {
			s.job.Error = err.Error()
		} else {
			s.job.Done = true
		}
		s.mu.Unlock()
		if err != nil {
			s.rec.Record(events.Error, source, "Setup failed: "+err.Error())
		} else {
			s.rec.Record(events.OK, source, "Setup finished. Restart to apply.")
		}
	}()
	httpx.JSON(w, map[string]bool{"ok": true})
}

// at records which step has been reached.
func (s *Service) at(step string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.job.Step = max(0, slices.Index(s.job.Steps, step))
}

func (s *Service) do(ctx context.Context, c choice) error {
	call := func(action string, body map[string]any) (id string, err error) {
		b, _ := json.Marshal(body)
		var out struct{ Message, ID string }
		if err := s.ask(ctx, action, b, &out); err != nil {
			return "", err
		}
		return out.ID, nil
	}
	// when a previously installed drive is still plugged in, the name may already be used
	unique := func(disk string) string {
		tree, err := storage.ReadBlocks(ctx)
		if err != nil {
			return c.Name
		}
		return pools.Unique(tree, c.Name, disk)
	}
	if c.Mode == "disk" {
		_, err := call("install", map[string]any{"disks": []string{c.Disk}, "name": unique(c.Disk)})
		return err
	}
	// do this first: if the USB stick cannot be written, we know at once, before touching any drive
	s.at("mode")
	if _, err := call("runmode", map[string]any{"mode": c.Mode}); err != nil {
		return err
	}
	id := c.Pool
	var err error
	switch c.Where {
	case "stick":
		s.at("pool")
		id, err = call("stick", map[string]any{"name": unique("")})
	case "new":
		s.at("pool")
		if err := s.clear(c.Disks, call); err != nil {
			return err
		}
		id, err = call("create", map[string]any{"name": unique(""), "level": c.Level, "disks": c.Disks, "fs": "btrfs"})
	case "pool":
		// one taken from another machine is not mounted yet; once mounted it is also mounted automatically at boot
		if l := s.disks.Layout(); l != nil && slices.ContainsFunc(l.Pools, func(p storage.Pool) bool { return p.ID == id && p.Mount == "" }) {
			_, err = call("mount", map[string]any{"pool": id})
		}
	}
	if err != nil {
		return err
	}
	s.at("save")
	_, err = call("system", map[string]any{"pool": id})
	return err
}

// clear clears the old content on the selected drives.
func (s *Service) clear(names []string, call func(string, map[string]any) (string, error)) error {
	for _, name := range names {
		tree, err := storage.ReadBlocks(context.Background())
		if err != nil {
			return err
		}
		i := slices.IndexFunc(tree, func(b storage.Block) bool { return b.Kname == name })
		if i < 0 || tree[i].Empty() { // drives in the same group were cleared together when the previous one was cleared
			continue
		}
		action := "wipe"
		if tree[i].Unused(tree) {
			action = "erase"
		}
		if _, err := call(action, map[string]any{"disks": []string{name}}); err != nil {
			return err
		}
	}
	return nil
}
