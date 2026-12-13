// Package storage shows drives, storage pools and mounted space.
package storage

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

const (
	topic       = "volumes"
	topicLayout = "disks"
	interval    = 30 * time.Second
	busy        = 5 * time.Second // while a background task is running
	nearFull    = 0.9
)

type Volume struct {
	ID      string `json:"id"` // mount point
	Name    string `json:"name"`
	FS      string `json:"fs"`
	Source  string `json:"source"`
	Network bool   `json:"network"`
	Online  bool   `json:"online"` // false when network storage is unreachable, with capacity 0
	Total   uint64 `json:"total"`  // bytes
	Used    uint64 `json:"used"`
	Free    uint64 `json:"free"` // available to normal users, excluding system reserved
}

func (v Volume) full() bool { return v.Total > 0 && float64(v.Used)/float64(v.Used+v.Free) >= nearFull }

type Publisher interface{ Publish(topic string, v any) }

type Recorder interface {
	Record(level events.Level, source, msg string)
}

type Service struct {
	pub     Publisher
	rec     Recorder
	tasks   Tasks
	prober  prober
	current atomic.Pointer[[]Volume]
	sent    bool // the list has been published once; with no storage pools it never changes, and the page waits for it
	layout  atomic.Pointer[Layout]
	changed chan struct{}
	usb     usbState

	mu   sync.Mutex
	jobs map[string]*waiting // key is job.key()

	// Wiped is called after a storage pool is formatted or deleted; the argument is the former mount path, used to drop old statistics
	Wiped func(mount string)
	// Fresh says setup isn't done yet; drives aren't mounted on their own until it is
	Fresh func(context.Context) bool
}

func New(p Publisher, r Recorder, t Tasks) *Service {
	s := &Service{pub: p, rec: r, tasks: t, changed: make(chan struct{}, 1), jobs: map[string]*waiting{}}
	s.current.Store(&[]Volume{})
	return s
}

// Layout is the drives and storage pools last read; empty before the first read.
func (s *Service) Layout() *Layout { return s.layout.Load() }

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/volumes", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, VolumesIn(i18n.Lang(r), *s.current.Load()))
	})
	mux.HandleFunc("POST /api/v1/pools/{action}", s.manage)
}

func (s *Service) Run(ctx context.Context) error {
	go s.watchBlocks(ctx)
	for {
		wait := interval
		// read the storage pools first, since mounts take their names from the pools
		if l, err := readLayout(ctx); err == nil {
			s.alert(s.layout.Swap(&l), l)
			s.watchUSB(&l)
			s.pub.Publish(topicLayout, s.withJobs(l))
			running := l.running()
			s.tasks.Track(source, running, s.settle(l))
			if len(running) > 0 {
				wait = busy
			}
		} else if ctx.Err() == nil {
			slog.Warn("read disks", "err", err)
		}
		s.refresh()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		case <-s.changed:
		}
	}
}

func (s *Service) refresh() {
	mounts, err := mounts("/proc/self/mountinfo")
	if err != nil {
		return
	}
	next := make([]Volume, len(mounts))
	l := s.layout.Load()
	for i, m := range mounts {
		next[i] = s.prober.probe(m)
		// the mount directory is a number like /mnt/pool1; use the storage pool's name
		if l != nil {
			if j := slices.IndexFunc(l.Pools, func(p Pool) bool { return p.Mount == m.ID && !p.System }); j >= 0 {
				next[i].Name = l.Pools[j].Name
			}
		}
	}
	prev := *s.current.Swap(&next)
	if s.sent && slices.Equal(prev, next) {
		return
	}
	s.sent = true
	s.pub.Publish(topic, next)
	s.warn(prev, next)
}

// alert notifies when a storage pool is degraded or a drive has problems; it also notifies when the program has just started, since the machine may have rebooted because of that.
func (s *Service) alert(prev *Layout, next Layout) {
	if prev == nil {
		prev = &Layout{}
	}
	for _, p := range next.Pools {
		if p.Degraded && !slices.ContainsFunc(prev.Pools, func(o Pool) bool { return o.ID == p.ID && o.Degraded }) {
			s.rec.Record(events.Error, source, fmt.Sprintf("Pool %s has a failed or missing drive. Replace it soon.", p.Name))
		}
		i := slices.IndexFunc(prev.Pools, func(o Pool) bool { return o.ID == p.ID })
		if i < 0 {
			continue
		}
		old := prev.Pools[i]
		// the hot spare stops being a spare and joins the pool: it took a failed drive's place and the pool rebuilds onto it
		if old.Spare != "" && p.Spare != old.Spare && slices.Contains(p.Disks, old.Spare) {
			s.rec.Record(events.Warn, source, fmt.Sprintf("Hot spare %s took over in %s. Rebuilding now", next.bay(old.Spare), p.Name))
		}
		if old.Action == "recover" && p.Action == "" && !p.Degraded {
			s.rec.Record(events.OK, source, fmt.Sprintf("%s finished rebuilding and is protected again", p.Name))
		}
	}
	for _, d := range next.Disks {
		if d.Smart == nil || d.Smart.Warn == "" && !d.Smart.Failed {
			continue
		}
		known := slices.ContainsFunc(prev.Disks, func(o Disk) bool {
			return o.ID == d.ID && o.Serial == d.Serial && o.Smart != nil && o.Smart.Failed == d.Smart.Failed && (o.Smart.Warn != "") == (d.Smart.Warn != "")
		})
		switch {
		case known:
		case d.Smart.Failed:
			s.rec.Record(events.Error, source, fmt.Sprintf("Drive %s is about to fail. Back it up and replace it soon.", d.Bay))
		default:
			s.rec.Record(events.Warn, source, fmt.Sprintf("Drive %s needs attention: %s", d.Bay, d.Smart.Warn))
		}
	}
}

// warn notifies only once, when a threshold has just been crossed.
func (s *Service) warn(prev, next []Volume) {
	for _, v := range next {
		i := slices.IndexFunc(prev, func(p Volume) bool { return p.ID == v.ID })
		if i >= 0 && prev[i].Online && v.full() && !prev[i].full() {
			s.rec.Record(events.Warn, "Storage", v.Name+" is running out of space (over 90%% used)")
		}
	}
}
