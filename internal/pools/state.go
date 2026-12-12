package pools

import (
	"encoding/json"
	"log/slog"
	"maps"
	"os"
)

const stateFile = "/var/lib/yesnas/state.json"

type scrub struct {
	T  int64 `json:"t"`
	OK bool  `json:"ok"`
}

// state is what must be remembered across restarts; the keys are all storage pool IDs (Tests uses drive serial numbers).
type state struct {
	Grow     map[string]bool       `json:"grow"`     // the file system has not been expanded after expansion
	Replaced map[string]string     `json:"replaced"` // drive replacement in progress; the value is the serial number of the removed drive, empty if a drive was already missing
	Checking map[string]bool       `json:"checking"`
	Scrubs   map[string]scrub      `json:"scrubs"`
	Bench    map[string][2]float64 `json:"bench"` // read, write MB/s
	Tests    map[string]int64      `json:"tests"`
	Dirs     map[string]string     `json:"dirs"` // mount directory, allocated at the first mount, independent of the name
	Last     int                   `json:"last"` // the last allocated poolN number; numbers of deleted ones are not reused
}

// state reads the state; if change is given, it modifies and saves. What is returned is a copy.
func (m *Manager) state(change func(*state)) state {
	m.saved.Lock()
	defer m.saved.Unlock()
	if m.st == nil {
		m.st = &state{}
		if b, err := os.ReadFile(stateFile); err == nil {
			if err := json.Unmarshal(b, m.st); err != nil {
				slog.Error("state", "err", err)
			}
		}
		s := m.st
		s.Grow, s.Replaced, s.Checking = orNew(s.Grow), orNew(s.Replaced), orNew(s.Checking)
		s.Scrubs, s.Bench, s.Tests = orNew(s.Scrubs), orNew(s.Bench), orNew(s.Tests)
		s.Dirs = orNew(s.Dirs)
	}
	if change != nil {
		change(m.st)
		b, err := json.Marshal(m.st)
		if err == nil {
			err = os.WriteFile(stateFile+".new", b, 0o600)
		}
		if err == nil {
			err = os.Rename(stateFile+".new", stateFile)
		}
		if err != nil {
			slog.Error("state", "err", err)
		}
	}
	s := *m.st
	s.Grow, s.Replaced, s.Checking = maps.Clone(s.Grow), maps.Clone(s.Replaced), maps.Clone(s.Checking)
	s.Scrubs, s.Bench, s.Tests = maps.Clone(s.Scrubs), maps.Clone(s.Bench), maps.Clone(s.Tests)
	s.Dirs = maps.Clone(s.Dirs)
	return s
}

func orNew[V any](m map[string]V) map[string]V {
	if m == nil {
		return map[string]V{}
	}
	return m
}
