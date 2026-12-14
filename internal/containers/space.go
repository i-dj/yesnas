package containers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/space"
)

// Space is for space analysis: how much is used in total, how much was added recently, and what can be cleaned up.
func (s *Service) Space(ctx context.Context, windows []int) (space.Docker, error) {
	out := space.Docker{New: map[int]int64{}}
	var raw struct {
		LayersSize int64
		Containers []struct{ SizeRw int64 }
		Volumes    []struct {
			CreatedAt time.Time
			UsageData struct{ Size int64 }
		}
		Images []struct {
			ID         string `json:"Id"`
			Size       int64
			SharedSize int64
			Containers int
		}
		BuildCache []struct {
			Size      int64
			InUse     bool
			Shared    bool
			CreatedAt time.Time
		}
	}
	if err := s.docker.get(ctx, "/v1.44/system/df", nil, &raw); err != nil {
		return out, err
	}
	add := func(at time.Time, n int64) {
		for _, w := range windows {
			if time.Since(at) < time.Duration(w)*24*time.Hour {
				out.New[w] += n
			}
		}
	}
	out.Total = raw.LayersSize
	for _, c := range raw.Containers {
		out.Total += c.SizeRw
	}
	for _, v := range raw.Volumes {
		out.Total += max(v.UsageData.Size, 0)
		add(v.CreatedAt, max(v.UsageData.Size, 0))
	}
	for _, b := range raw.BuildCache {
		if b.Shared { // shared with the image; already counted
			continue
		}
		out.Total += b.Size
		add(b.CreatedAt, b.Size)
		if !b.InUse {
			out.Builds += b.Size
		}
	}
	for _, i := range raw.Images {
		own := i.Size - max(i.SharedSize, 0)
		if i.Containers == 0 {
			out.Idle += own
		}
		var d struct {
			Metadata struct{ LastTagTime time.Time }
		}
		if s.docker.get(ctx, "/images/"+i.ID+"/json", nil, &d) == nil {
			add(d.Metadata.LastTagTime, own)
		}
	}
	for _, c := range *s.current.Load() {
		if c.Dir != "" && !slices.Contains(out.Dirs, c.Dir) {
			out.Dirs = append(out.Dirs, c.Dir)
		}
		for _, m := range c.Mounts {
			if !m.RO && m.Type == "bind" && m.Source != "/" && !slices.Contains(out.Binds, m.Source) {
				out.Binds = append(out.Binds, m.Source)
			}
		}
	}
	return out, nil
}

// pruneBuilds deletes the cache left over from building images and returns the number of bytes freed.
func (s *Service) pruneBuilds(ctx context.Context) (uint64, error) {
	body, err := s.docker.do(ctx, http.MethodPost, "/build/prune", url.Values{"all": {"true"}})
	if err != nil {
		return 0, err
	}
	defer body.Close()
	var out struct{ SpaceReclaimed uint64 }
	if err := json.NewDecoder(body).Decode(&out); err != nil {
		return 0, err
	}
	s.rec.Record(events.Info, source, fmt.Sprintf("Cleaned up the build cache, freed %.1f GB", float64(out.SpaceReclaimed)/1e9))
	return out.SpaceReclaimed, nil
}
