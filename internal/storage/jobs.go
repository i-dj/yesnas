package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"yesnas/internal/tasks"
)

const jobKey = "job:"

var jobNames = map[string]string{"create": "Creating…", "format": "Formatting…", "delete": "Deleting…"}

// job is a create, format or delete in progress. While it runs the drive contents are incomplete,
// so the storage pool is shown as it was before it started, and the drives cannot be used for anything else.
//
// It is executed by the root component and is not interrupted by a YesNAS restart; the content is stored in the task's key and waited on again after a restart.
type job struct {
	Action string   `json:"action"`
	Name   string   `json:"name"` // new name
	ID     string   `json:"id"`   // the original storage pool, empty when creating
	Old    string   `json:"old"`  // the displayed name
	FS     string   `json:"fs"`
	Level  string   `json:"level"`
	Size   uint64   `json:"size"`
	Enc    bool     `json:"enc"`
	Disks  []string `json:"disks"`
}

func (j job) key() string {
	b, _ := json.Marshal(j)
	return jobKey + string(b)
}

func (j job) uses(disks []string) bool {
	return slices.ContainsFunc(disks, func(d string) bool { return slices.Contains(j.Disks, d) })
}

// waiting is the state of a job; done means that after a restart it was already seen to finish and only the result remains to be judged.
type waiting struct {
	job
	done bool
}

// newJob returns a job when the operation makes the storage pool temporarily disappear.
func (l Layout) newJob(action string, r request) (job, bool) {
	if action == "create" {
		j := job{Action: action, Name: r.Name, Old: r.Name, FS: r.FS, Level: r.Level, Enc: r.Enc, Disks: r.Disks}
		return j, len(r.Disks) > 0
	}
	i := slices.IndexFunc(l.Pools, func(p Pool) bool { return p.ID == r.Pool })
	if jobNames[action] == "" || i < 0 || l.Pools[i].System {
		return job{}, false
	}
	p := l.Pools[i]
	j := job{Action: action, Name: r.Name, ID: p.ID, Old: p.Name, FS: p.FS, Level: p.Level, Size: p.Size, Enc: p.Enc, Disks: slices.Clone(p.Disks)}
	if p.Spare != "" {
		j.Disks = append(j.Disks, p.Spare)
	}
	return j, true
}

// capacity estimates how large a new storage pool will be: with redundancy it is computed from the smallest drive.
func (l Layout) capacity(level string, disks []string) uint64 {
	var sum, least uint64
	for _, d := range l.Disks {
		if slices.Contains(disks, d.ID) {
			sum += d.Size
			if least == 0 || d.Size < least {
				least = d.Size
			}
		}
	}
	lost := map[string]int{"RAID 1": len(disks) - 1, "RAID 5": 1, "RAID 6": 2}[level]
	if lost == 0 {
		return sum
	}
	return least * uint64(max(len(disks)-lost, 0))
}

// blocked explains why when the storage pool or drive to operate on is busy.
func (s *Service) blocked(r request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.jobs {
		if r.Pool != "" && r.Pool == w.ID || w.uses(r.Disks) {
			return fmt.Errorf("%s %s. Wait for it to finish.", jobNames[w.Action], w.Old)
		}
	}
	return nil
}

func (s *Service) addJob(j job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs[j.key()] = &waiting{job: j}
}

func (s *Service) dropJob(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.jobs, key)
}

// withJobs returns what the web page shows; l itself is unchanged.
func (s *Service) withJobs(l Layout) Layout {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.jobs) == 0 {
		return l
	}
	l.Disks, l.Pools = slices.Clone(l.Disks), slices.Clone(l.Pools)
	for _, w := range s.jobs {
		l.Pools = slices.DeleteFunc(l.Pools, func(p Pool) bool { return !p.System && (p.ID == w.ID || w.uses(p.Disks)) })
		p := Pool{ID: w.ID, Name: w.Old, FS: w.FS, Level: w.Level, Size: w.Size, Enc: w.Enc, Disks: w.Disks, Doing: jobNames[w.Action]}
		if p.ID == "" {
			p.ID = "new:" + w.Old
		}
		l.Pools = append(l.Pools, p)
		for i, d := range l.Disks {
			if slices.Contains(w.Disks, d.ID) {
				l.Disks[i].Empty, l.Disks[i].Old = false, nil
			}
		}
	}
	return l
}

// settle is the same as Layout.settle, and also handles jobs: one seen for the first time after a restart is waited on. Called inside Track, so tasks cannot be used again.
func (s *Service) settle(l Layout) func(key string, start int64) error {
	return func(key string, start int64) error {
		text, ok := strings.CutPrefix(key, jobKey)
		if !ok {
			return l.settle(key, start)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		w := s.jobs[key]
		if w == nil {
			w = &waiting{}
			if json.Unmarshal([]byte(text), &w.job) != nil {
				return tasks.ErrGone
			}
			s.jobs[key] = w
			go s.resume(w)
			s.poke()
			return tasks.ErrPending
		}
		if !w.done {
			return tasks.ErrPending
		}
		delete(s.jobs, key)
		s.hush(w.Disks, time.Now().Add(quietAfter))
		s.poke()
		return l.outcome(w.job)
	}
}

// resume waits for the root component to become free. It does one thing at a time, so a nonexistent operation gets no response until the earlier ones finish.
func (s *Service) resume(w *waiting) {
	_, _ = CallHelper(context.Background(), "wait", []byte("{}"))
	s.mu.Lock()
	w.done = true
	s.mu.Unlock()
	s.poke()
}

// outcome judges from the drives' current state whether the job finished.
func (l Layout) outcome(j job) error {
	ok := slices.ContainsFunc(l.Pools, func(p Pool) bool { return p.Name == j.Name && p.ID != j.ID && j.uses(p.Disks) })
	if j.Action == "delete" {
		ok = !slices.ContainsFunc(l.Pools, func(p Pool) bool { return p.ID == j.ID })
	}
	if !ok {
		return errors.New("Didn't finish. Try again.")
	}
	return nil
}
