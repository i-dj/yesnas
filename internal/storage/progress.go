package storage

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"yesnas/internal/tasks"
)

const source = "Storage"

type Tasks interface {
	Begin(source, name, detail string) (end func(error))
	BeginKey(source, key, name, detail string) (end func(error))
	Track(source string, running []tasks.Progress, settle func(key string, start int64) error)
}

var actionNames = map[string]string{"resync": "Sync", "recover": "Rebuild", "reshape": "Expand", "check": "Scrub", "repair": "Repair"}

// running lists the syncs, rebuilds, expansions, scrubs and drive tests in progress.
func (l Layout) running() (out []tasks.Progress) {
	for _, p := range l.Pools {
		switch {
		case actionNames[p.Action] != "":
			out = append(out, tasks.Progress{Key: p.Action + ":" + p.ID, Name: actionNames[p.Action] + "Storage pool " + p.Name, Detail: l.reason(p) + " · " + p.Level, Pct: p.Pct, Left: p.array.Left, Speed: p.array.Speed})
		case p.scrubbing():
			out = append(out, tasks.Progress{Key: "scrub:" + p.ID, Name: opWhat("scrub", p.Name), Detail: "Checking data for corruption · " + p.Level, Pct: p.Info.Pct})
		}
	}
	for _, d := range l.Disks {
		if d.Smart != nil && d.Smart.Testing != nil {
			out = append(out, tasks.Progress{Key: "test:" + d.ID, Name: opWhat("test", d.Bay), Detail: d.Model, Pct: float64(*d.Smart.Testing)})
		}
	}
	return out
}

// reason explains why the array is doing this.
func (l Layout) reason(p Pool) string {
	a := p.array
	switch p.Action {
	case "resync":
		return "Syncing data across drives. You can keep using the pool."
	case "recover":
		if a.Leaving != "" {
			return fmt.Sprintf("Replacing drive %s → %s", l.bay(a.Leaving), l.bay(a.Joining))
		}
		return "The original drive failed or is missing. Restoring data to " + l.bay(a.Joining)
	case "reshape":
		return fmt.Sprintf("Adding %s, going from %d to %d drives", l.bay(a.Joining), a.Was, a.Disks)
	case "repair":
		return "Repairing inconsistent data between drives"
	}
	return "Checking that data is consistent between drives"
}

// bay is the drive's position; when the member is a partition, it is by the drive it is on.
func (l Layout) bay(member string) string {
	for _, d := range l.Disks {
		if member == d.ID || strings.HasPrefix(member, d.ID+"p") || d.Kind != "NVMe" && strings.HasPrefix(member, d.ID) {
			return d.Bay
		}
	}
	return cmp.Or(member, "New drive")
}

// scrubbing is btrfs's own scrub; for an ext4 array the scrub is read from the array state.
func (p Pool) scrubbing() bool { return p.FS == "btrfs" && p.Info != nil && p.Info.Scrubbing }

// settle judges the outcome of a task that is no longer running.
func (l Layout) settle(key string, start int64) error {
	kind, id, _ := strings.Cut(key, ":")
	if kind == "test" {
		i := slices.IndexFunc(l.Disks, func(d Disk) bool { return d.ID == id })
		switch {
		case i < 0:
			return tasks.ErrGone
		case l.Disks[i].Smart == nil: // the root component is not running, so the result is not yet known
			return tasks.ErrPending
		case l.Disks[i].Smart.Failed, l.Disks[i].Smart.Result == "failed":
			return errors.New("The drive failed the test. Back it up and replace it soon.")
		case l.Disks[i].Smart.Result == "stopped":
			return errors.New("The test was interrupted and didn't finish")
		}
		return nil
	}
	i := slices.IndexFunc(l.Pools, func(p Pool) bool { return p.ID == id })
	if i < 0 {
		return tasks.ErrGone
	}
	p := l.Pools[i]
	switch {
	case kind == "scrub" && p.Info == nil:
		return tasks.ErrPending
	case kind == "scrub" && p.Info.Pct > 0 && p.Info.Pct < 95:
		return errors.New("The scrub was interrupted and didn't finish")
	case kind == "scrub" && !p.Info.ScrubOK:
		return errors.New("Data errors found. Check the drives and back up your data.")
	case kind == "check" && p.Info != nil && p.Info.Scrubbing: // the root component records the result later
		return tasks.ErrPending
	case kind == "check" && p.Info != nil && p.Info.Scrub >= start && !p.Info.ScrubOK:
		return errors.New("Inconsistent data found. Check the drives and back up your data.")
	case p.Degraded && kind != "scrub":
		return errors.New("The array is missing a drive and didn't finish")
	}
	return nil
}

// begin registers a time-consuming operation as a background task; ones that finish quickly are not registered.
func (s *Service) begin(action string, r request) (end func(error)) {
	var pool, disk string
	begin := s.tasks.Begin
	if l := s.layout.Load(); l != nil {
		if len(r.Disks) > 0 {
			disk = l.bay(r.Disks[0])
		}
		for _, p := range l.Pools {
			if p.ID == r.Pool {
				pool = p.Name
			}
		}
	}
	if l := s.layout.Load(); l != nil {
		if j, ok := l.newJob(action, r); ok {
			if action == "create" {
				j.Size = l.capacity(j.Level, j.Disks)
			}
			s.addJob(j)
			begin = func(source, name, detail string) func(error) {
				end := s.tasks.BeginKey(source, j.key(), name, detail)
				s.poke()
				return func(err error) {
					end(err)
					s.dropJob(j.key())
				}
			}
		}
	}
	switch action {
	case "create":
		return begin(source, opWhat("create", r.Name), fmt.Sprintf("%s · %d drives", r.Level, len(r.Disks)))
	case "format":
		return begin(source, opWhat("format", pool), "Erase data and create again")
	case "delete":
		return begin(source, opWhat("delete", pool), "Erase data and free the drives")
	case "wipe":
		return s.tasks.Begin(source, opWhat("wipe", disk), "Remove leftover data")
	case "bench":
		return s.tasks.Begin(source, opWhat("bench", pool), "Measure read and write speed")
	}
	return func(error) {}
}
