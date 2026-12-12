// Package vmhost is the VM's part on the root side: the VM itself runs as an ordinary user; this only opens KVM, the LAN network card and passthrough hardware for it.
package vmhost

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

type Request struct {
	ID   string   `json:"id"`
	MAC  string   `json:"mac"`
	LAN  bool     `json:"lan"` // has its own IP on the LAN
	IP   string   `json:"ip"`  // manually set IP
	Dev  []string `json:"dev"` // hardware passed through
	PID  int      `json:"pid"`
	Lock int      `json:"lock"` // memory that can be locked, MB
}

type Reply struct {
	Tap string `json:"tap"` // device file of the LAN network card
}

type Host struct{ UID, GID int }

var (
	idOK  = regexp.MustCompile(`^[a-z0-9]{8}$`)
	macOK = regexp.MustCompile(`^52:54:00(:[0-9a-f]{2}){3}$`)
)

func (h Host) Do(ctx context.Context, action string, r Request) (out Reply, err error) {
	if action == "check" {
		return out, h.kvm()
	}
	if !idOK.MatchString(r.ID) {
		return out, errors.New("Invalid VM")
	}
	name := "yv" + r.ID
	switch action {
	case "prepare":
		if err := h.kvm(); err != nil {
			return out, err
		}
		for i, d := range r.Dev {
			if err := h.take(ctx, d); err != nil {
				for _, x := range r.Dev[:i+1] {
					_ = give(x)
				}
				return out, err
			}
		}
		if !r.LAN {
			return out, nil
		}
		if !macOK.MatchString(r.MAC) {
			return out, errors.New("Invalid MAC address")
		}
		drop(ctx, name)
		out.Tap, err = h.tap(ctx, name, r.MAC)
		if ip, bad := netip.ParseAddr(r.IP); err == nil && bad == nil && ip.Is4() {
			err = pin(ctx, name, ip.String())
		}
		if err != nil {
			drop(ctx, name)
		}
		return out, err
	case "fixed":
		if !macOK.MatchString(r.MAC) {
			return out, errors.New("Invalid MAC address")
		}
		return out, fixed(ctx, name, r.MAC, r.IP)
	case "unlock":
		return out, h.unlock(r.ID, r.PID, r.Lock)
	case "usb":
		if len(r.Dev) != 1 {
			return out, errors.New("Invalid device")
		}
		return out, h.usb(r.Dev[0])
	case "release":
		for _, d := range r.Dev {
			err = errors.Join(err, give(d))
		}
		return out, err
	case "remove":
		drop(ctx, name)
		return out, nil
	}
	return out, errors.New("Unknown action")
}

// kvm lets the user running YesNAS use hardware virtualization; it reverts after a reboot, so it is done every time.
func (h Host) kvm() error {
	if _, err := os.Stat("/dev/kvm"); err != nil {
		return errors.New("CPU virtualization is turned off. Enable VT-x or AMD-V in the BIOS.")
	}
	return os.Chown("/dev/kvm", h.UID, -1)
}

// tap splits a virtual network card off the card used for internet access, without changing the card's own settings.
func (h Host) tap(ctx context.Context, name, mac string) (string, error) {
	b, _ := exec.CommandContext(ctx, "ip", "-4", "route", "show", "default").Output()
	f := strings.Fields(string(b))
	parent := ""
	for i, x := range f {
		if x == "dev" && i+1 < len(f) {
			parent = f[i+1]
			break
		}
	}
	if parent == "" {
		return "", errors.New("The NAS isn't connected to a network")
	}
	for _, args := range [][]string{
		{"link", "add", "link", parent, "name", name, "address", mac, "type", "macvtap", "mode", "bridge"},
		{"link", "set", name, "up"},
	} {
		if b, err := exec.CommandContext(ctx, "ip", args...).CombinedOutput(); err != nil {
			slog.Error("macvtap", "args", args, "out", string(b))
			return "", errors.New("This network adapter doesn't support giving VMs their own IP. Use shared networking instead.")
		}
	}
	i, err := net.InterfaceByName(name)
	if err != nil {
		return "", err
	}
	_ = exec.CommandContext(ctx, "udevadm", "settle", "--timeout=5").Run() // wait for the system to finish setting permissions before changing
	dev := "/dev/tap" + strconv.Itoa(i.Index)
	return dev, os.Chown(dev, h.UID, h.GID)
}

func drop(ctx context.Context, name string) {
	if _, err := net.InterfaceByName(name); err == nil {
		_ = exec.CommandContext(ctx, "ip", "link", "del", name).Run()
	}
}
