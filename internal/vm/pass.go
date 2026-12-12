package vm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"yesnas/internal/events"
	"yesnas/internal/vmhost"
)

// Dev is hardware passed through to a VM. USB can be plugged and unplugged at any time; PCI is taken from the NAS at start and returned after shutdown.
type Dev struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func (v VM) pci() (out []string) {
	for _, d := range v.Devs {
		if vmhost.IsPCI(d.ID) {
			out = append(out, d.ID)
		}
	}
	return out
}

func (v VM) pciFuncs() (out []string) {
	for _, d := range v.pci() {
		out = append(out, vmhost.Functions(d)...)
	}
	return out
}

func (v VM) usb() bool { return len(v.Devs) > len(v.pci()) }

func (v VM) has(id string) int {
	return slices.IndexFunc(v.Devs, func(d Dev) bool { return vmhost.Same(d.ID, id) })
}

func (v VM) live() bool { return slices.ContainsFunc(v.Snaps, func(x Snap) bool { return x.Live }) }

// devices are the hardware on this NAS that can be passed through; which VM it is given to also counts as in use.
func (s *Service) devices(ctx context.Context) []vmhost.Device {
	out := vmhost.Devices(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range out {
		for _, v := range s.list {
			if v.has(out[i].ID) >= 0 {
				out[i].Busy = "Assigned to " + v.Name
			}
		}
	}
	return out
}

func (s *Service) attach(ctx context.Context, v VM, n now, id string) error {
	all := s.devices(ctx)
	i := slices.IndexFunc(all, func(d vmhost.Device) bool { return d.ID == id })
	if i < 0 {
		return errors.New("Couldn't find this hardware")
	}
	d := all[i]
	if d.Busy != "" {
		return errors.New(d.Busy)
	}
	if err := pciReady(n, d.ID); err != nil {
		return err
	}
	if vmhost.IsPCI(d.ID) && v.live() {
		return errLive
	}
	s.rec.Record(events.Info, source, fmt.Sprintf("%s: passed through %s", v.Name, d.Name))
	return s.edit(v.ID, func(x *VM) { x.Devs = append(slices.Clone(x.Devs), Dev{d.ID, d.Kind, d.Name}) })
}

func pciReady(n now, id string) error {
	if vmhost.IsPCI(id) && n.State != "stopped" {
		return errors.New("Shut down the VM first")
	}
	return nil
}

func (s *Service) detach(ctx context.Context, v VM, n now, id string) error {
	i := slices.IndexFunc(v.Devs, func(d Dev) bool { return d.ID == id })
	if i < 0 {
		return nil
	}
	if err := pciReady(n, id); err != nil {
		return err
	}
	if vmhost.IsPCI(id) {
		if err := ask(ctx, "release", vmhost.Request{ID: v.ID, Dev: []string{id}}, &vmhost.Reply{}); err != nil {
			return err
		}
	}
	s.rec.Record(events.Info, source, fmt.Sprintf("%s: stopped passing through %s", v.Name, v.Devs[i].Name))
	err := s.edit(v.ID, func(x *VM) { x.Devs = slices.DeleteFunc(slices.Clone(x.Devs), func(d Dev) bool { return d.ID == id }) })
	if err == nil && !vmhost.IsPCI(id) && n.State != "stopped" {
		v.Devs = slices.DeleteFunc(slices.Clone(v.Devs), func(d Dev) bool { return d.ID == id })
		s.hw.Lock()
		err = s.plug(ctx, v)
		s.hw.Unlock()
	}
	return err
}

// hardware runs after each status check: for a stopped VM it returns the hardware to the NAS, for a running one it attaches USB according to plugging and unplugging.
func (s *Service) hardware(ctx context.Context, id string) {
	if !s.hw.TryLock() {
		return
	}
	defer s.hw.Unlock()
	v, n, err := s.find(id)
	if err != nil || n.busy != "" {
		return
	}
	switch {
	case n.State == "stopped" && !n.freed:
		if len(v.pci()) > 0 {
			if err := ask(ctx, "release", vmhost.Request{ID: id, Dev: v.pci()}, &vmhost.Reply{}); err != nil {
				slog.Error("release devices", "vm", id, "err", err)
				return
			}
		}
		s.mu.Lock()
		s.at(id).freed = true
		s.mu.Unlock()
	case (n.State == "running" || n.State == "paused") && v.usb():
		if err := s.plug(ctx, v); err != nil {
			slog.Error("plug usb", "vm", id, "err", err)
		}
	}
}

const usbPrefix = "usbhost-"

// plug makes the USB devices in the VM match those currently plugged in; hw must be held when calling.
func (s *Service) plug(ctx context.Context, v VM) error {
	want := map[string]string{}
	for _, d := range v.Devs {
		if bus, dev := vmhost.FindUSB(d.ID); bus > 0 {
			want[fmt.Sprintf("%s%d-%d", usbPrefix, bus, dev)] = d.ID
		}
	}
	return qmp(ctx, s.run(v.ID, "qmp"), func(do func(string, any, any) error) error {
		var have []struct{ Name string }
		if err := do("qom-list", map[string]any{"path": "/machine/peripheral"}, &have); err != nil {
			return err
		}
		for _, h := range have {
			if !strings.HasPrefix(h.Name, usbPrefix) {
				continue
			}
			if want[h.Name] == "" {
				if err := do("device_del", map[string]any{"id": h.Name}, nil); err != nil {
					return err
				}
			}
			delete(want, h.Name)
		}
		var errs error
		for name, id := range want {
			err := ask(ctx, "usb", vmhost.Request{ID: v.ID, Dev: []string{id}}, &vmhost.Reply{})
			if err == nil {
				var bus, dev int
				_, _ = fmt.Sscanf(name, usbPrefix+"%d-%d", &bus, &dev)
				err = do("device_add", map[string]any{"driver": "usb-host", "id": name, "hostbus": bus, "hostaddr": dev}, nil)
			}
			errs = errors.Join(errs, err)
		}
		return errs
	})
}
