package metrics

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"yesnas/internal/httpx"
)

const (
	topic     = "metrics"
	retention = 30 * 24 * time.Hour
)

type Publisher interface{ Publish(topic string, v any) }

type Service struct {
	reader  *Reader
	store   *Store
	pub     Publisher
	history *History
}

func New(r *Reader, s *Store, p Publisher) *Service {
	return &Service{reader: r, store: s, pub: p, history: NewHistory()}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/metrics", func(w http.ResponseWriter, r *http.Request) {
		list, ok := s.history.List(Range(r.URL.Query().Get("range")), time.Now())
		if !ok {
			httpx.Fail(w, http.StatusBadRequest, "range must be live, hour or day")
			return
		}
		httpx.Big(w, r, list)
	})
}

func (s *Service) Run(ctx context.Context) error {
	past, err := s.store.Since(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		slog.Warn("restore metrics", "err", err)
	}
	s.history.Restore(past)

	// writing to the database goes in a separate goroutine: however slow the database, the per-second sampling is not affected
	minutes := make(chan Sample, 10)
	go s.persist(ctx, minutes)

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			sample, ok := s.reader.Read(now)
			if !ok {
				continue
			}
			s.pub.Publish(topic, sample)
			if minute, ok := s.history.Add(sample); ok {
				select {
				case minutes <- minute:
				default:
					slog.Warn("metrics dropped: database too slow")
				}
			}
		}
	}
}

func (s *Service) persist(ctx context.Context, minutes <-chan Sample) {
	prune := time.NewTicker(24 * time.Hour)
	defer prune.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case m := <-minutes:
			err = s.store.Save(ctx, m)
		case now := <-prune.C:
			err = s.store.Prune(ctx, now.Add(-retention))
		}
		if err != nil && ctx.Err() == nil {
			slog.Error("persist metrics", "err", err)
		}
	}
}
