package vm

// VM snapshots.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"yesnas/internal/events"
)

func (s *Service) snaps(ctx context.Context, v VM, on bool, action, name, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	socket := s.run(v.ID, "qmp")
	at := slices.IndexFunc(v.Snaps, func(x Snap) bool { return x.ID == id })
	offline := func(flag, tag string) error {
		t := time.Now().UnixMilli()
		if at >= 0 {
			t = v.Snaps[at].T
		}
		files := []string{v.disk(), v.vars(), v.mem()}
		for _, d := range v.snapped(t) {
			files = append(files, d.Path)
		}
		for _, f := range files {
			if err := img(ctx, "snapshot", flag, tag, f); err != nil {
				return err
			}
		}
		return nil
	}
	if action != "snapshot" && at < 0 {
		return errors.New("Snapshot not found")
	}
	_, n, _ := s.find(v.ID)
	if n.State != "running" && n.State != "paused" && n.State != "stopped" {
		return errors.New("Another operation is in progress. Wait a moment.")
	}
	done, err := s.hold(v.ID, n.State, 10*time.Minute)
	if err != nil {
		return err
	}
	defer done()
	if on && action == "snapshot" && len(v.pci()) > 0 {
		return errors.New("PCI hardware is passed through. Shut down the VM before taking a snapshot.")
	}
	if on && action == "snapshot" {
		switch {
		case n.Pending:
			return errors.New("Some hardware changes haven't taken effect yet. Restart the VM first.")
		case v.Kind == "linux" && len(v.Folders) > 0:
			return errors.New("Shared folders are added. Shut down the VM before taking a snapshot.")
		case len(v.snapped(time.Now().UnixMilli())) < len(v.Disks):
			return errors.New("A drive isn't in qcow2 format. Shut down the VM before taking a snapshot; the snapshot won't include that drive.")
		}
	}
	if on && action != "unsnap" && v.usb() { // a memory snapshot cannot contain USB devices; they are reattached automatically afterwards
		x := v
		x.Devs = nil
		s.hw.Lock()
		err := s.plug(ctx, x)
		s.hw.Unlock()
		if err != nil {
			return err
		}
	}
	switch action {
	case "snapshot":
		x := Snap{ID: newID(), Name: name, T: time.Now().UnixMilli(), Live: on}
		if x.Name == "" {
			x.Name = fmt.Sprintf("Manual snapshot %d", len(v.Snaps)+1)
		}
		if on {
			err = qmp(ctx, socket, func(do func(string, any, any) error) error {
				return job(ctx, do, "snapshot-save", map[string]any{"tag": x.ID, "vmstate": "mem", "devices": v.nodes()})
			})
		} else {
			err = offline("-c", x.ID)
		}
		if err != nil {
			return errors.New("Couldn't take the snapshot: " + err.Error())
		}
		s.rec.Record(events.OK, source, fmt.Sprintf("%s: took snapshot \"%s\"", v.Name, x.Name))
		return s.edit(v.ID, func(m *VM) { m.Snaps = append([]Snap{x}, m.Snaps...) })
	case "unsnap":
		if on {
			err = qmp(ctx, socket, func(do func(string, any, any) error) error {
				return job(ctx, do, "snapshot-delete", map[string]any{"tag": id, "devices": v.nodes()})
			})
		} else {
			err = offline("-d", id)
		}
		if err != nil {
			return err
		}
		return s.edit(v.ID, func(m *VM) { m.Snaps = slices.DeleteFunc(m.Snaps, func(x Snap) bool { return x.ID == id }) })
	}
	x := v.Snaps[at]
	switch {
	case x.Live && on:
		err = s.load(ctx, v, id)
	case x.Live:
		done()
		err = s.start(ctx, v, id)
	default:
		if on {
			if err := s.kill(ctx, v); err != nil {
				return err
			}
		}
		if err = offline("-a", id); err == nil && on {
			done()
			err = s.start(ctx, v, "")
		}
	}
	if err == nil {
		_ = s.edit(v.ID, func(m *VM) { m.Tools = false }) // it may not have been installed then; installing again does no harm
		s.rec.Record(events.Warn, source, fmt.Sprintf("%s: rolled back to snapshot \"%s\"", v.Name, x.Name))
	}
	return err
}
