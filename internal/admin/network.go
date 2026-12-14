package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"yesnas/internal/sys"
)

const (
	netplanDir = "/etc/netplan"
	netBackup  = "/var/lib/yesnas/netplan"
	// if nobody connects from the web page within tryFor, revert the network settings
	tryFor = 3 * time.Minute
)

// network changes network settings. A wrong change can cut the machine off, so the change is kept only if someone can connect afterwards; otherwise it is reverted automatically.
type network struct {
	lock    sync.Locker // the Manager's lock; the timer runs outside operations, so it must take the lock itself
	revert  *time.Timer
	applied bool
	undone  bool // a change was undone because nobody confirmed it; told at the next keep, for the log
}

var ifacePattern = regexp.MustCompile(`^[a-zA-Z0-9]{1,15}$`)

type object = map[string]any

func (n *network) change(ctx context.Context, action string, r Request) (string, error) {
	if n.revert != nil {
		return "", errors.New("The last network change hasn't been confirmed yet. Try again later")
	}
	if _, err := os.Stat("/sys/class/net/" + r.Iface + "/device"); err != nil || !ifacePattern.MatchString(r.Iface) {
		return "", errors.New("Network interface not found")
	}
	kind, hint := "ethernets.", "90-yesnas"
	found, ok := origin(netplanDir, r.Iface)
	if ok {
		hint = found
	}
	wifi := wireless(r.Iface)
	if wifi {
		kind = "wifis."
	}
	var clear, set object
	var config []byte
	var msg string
	var err error
	join := action == "wifi" || action == "wifi-off"
	switch {
	case join && !wifi:
		err = errors.New("This isn't a wireless adapter")
	case action == "wifi":
		msg = "Connected to Wi-Fi " + r.SSID
		config, err = wifiConfig(r.Iface, r.SSID, r.Pass)
	case join:
		msg = "Disconnected from Wi-Fi"
	case wifi && !ok:
		err = errors.New("Connect to Wi-Fi first")
	default:
		clear, set, msg, err = plan(action, r)
	}
	if err != nil {
		return "", err
	}
	// wired first; the Wi-Fi default route ranks after it
	if routes, ok := set["routes"].([]object); ok && wifi {
		routes[0]["metric"] = 600
	}
	if err := os.RemoveAll(netBackup); err != nil {
		return "", err
	}
	if err := copyDir(netplanDir, netBackup); err != nil {
		return "", err
	}
	if join {
		err = setWifi(ctx, r.Iface, config)
	} else {
		// the list is merged with the original, so clear it first and then write
		for _, v := range []object{clear, set} {
			b, _ := json.Marshal(v)
			if err = sys.Run(ctx, "netplan", "set", "--origin-hint", hint, kind+r.Iface+"="+string(b)); err != nil {
				break
			}
		}
	}
	if err == nil {
		err = sys.Run(ctx, "netplan", "generate")
	}
	if err != nil {
		n.restoreFiles()
		return "", err
	}
	n.applied = false
	// apply after a short wait so the web page gets the result first
	time.AfterFunc(time.Second, func() {
		if err := sys.Run(context.Background(), "netplan", "apply"); err != nil {
			slog.Error("netplan apply", "err", err)
		}
		time.Sleep(5 * time.Second) // the old address disappears after a while; connections made before that don't count
		n.lock.Lock()
		defer n.lock.Unlock()
		n.applied = true
	})
	n.revert = time.AfterFunc(tryFor, func() {
		n.lock.Lock()
		defer n.lock.Unlock()
		if n.revert != nil { // it was not confirmed at the last moment
			n.restoreFiles()
			n.revert = nil
			n.undone = true
		}
	})
	return msg, nil
}

// plan turns the request into what netplan must clear and what it must write.
func plan(action string, r Request) (clear, set object, msg string, err error) {
	if action == "ipv6" {
		if r.On {
			return object{"link-local": nil, "accept-ra": nil}, object{"accept-ra": true}, fmt.Sprintf("Turned on IPv6 for %s", r.Iface), nil
		}
		return object{"link-local": nil}, object{"link-local": []string{}, "accept-ra": false}, fmt.Sprintf("Turned off IPv6 for %s", r.Iface), nil
	}
	for _, d := range r.DNS {
		if a, err := netip.ParseAddr(d); err != nil || a.IsUnspecified() || a.Zone() != "" {
			return nil, nil, "", errors.New("Invalid DNS address")
		}
	}
	if !r.DHCP && len(r.DNS) == 0 {
		return nil, nil, "", errors.New("Enter a DNS server when setting the address manually")
	}
	clear, set = object{"nameservers": nil, "dhcp4-overrides": nil}, object{}
	if len(r.DNS) > 0 {
		set["nameservers"] = object{"addresses": r.DNS}
		if r.DHCP {
			set["dhcp4-overrides"] = object{"use-dns": false}
		}
	}
	if action == "dns" {
		msg = "Changed DNS to " + strings.Join(r.DNS, ", ")
		if len(r.DNS) == 0 {
			msg = "Set DNS to automatic"
			set["dhcp4"] = true
		}
		return clear, set, msg, nil
	}
	clear["addresses"], clear["routes"], clear["gateway4"] = nil, nil, nil
	set["dhcp4"] = r.DHCP
	if r.DHCP {
		return clear, set, r.Iface + " now gets its address automatically", nil
	}
	ip, err1 := netip.ParseAddr(r.IP)
	gw, err2 := netip.ParseAddr(r.Gateway)
	if err1 != nil || err2 != nil || !ip.Is4() || !gw.Is4() || r.Prefix < 8 || r.Prefix > 30 || ip == gw || !ip.IsGlobalUnicast() ||
		!netip.PrefixFrom(ip, r.Prefix).Masked().Contains(gw) {
		return nil, nil, "", errors.New("Invalid IP address, subnet prefix, or gateway")
	}
	set["addresses"] = []string{fmt.Sprintf("%s/%d", ip, r.Prefix)}
	set["routes"] = []object{{"to": "default", "via": gw.String()}}
	return clear, set, fmt.Sprintf("Changed the address of %s to %s/%d", r.Iface, ip, r.Prefix), nil
}

// origin finds which file the interface is written in, so changes go back to the same file.
func origin(dir, iface string) (hint string, ok bool) {
	files, _ := filepath.Glob(dir + "/*.yaml")
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && strings.Contains(string(b), iface+":") {
			return strings.TrimSuffix(filepath.Base(f), ".yaml"), true
		}
	}
	return "", false
}

// keep means someone connected, so the new settings are kept; it returns whether it is still waiting to take effect.
// keep confirms a network change that is being tried; msg is for the log when something happened.
func (n *network) keep() (pending bool, msg string) {
	if n.revert == nil {
		if n.undone {
			n.undone = false
			return false, "The network change wasn't confirmed in time, so it was undone"
		}
		return false, ""
	}
	if !n.applied {
		return true, ""
	}
	n.revert.Stop()
	n.revert = nil
	_ = os.RemoveAll(netBackup)
	slog.Info("network kept")
	return false, "Kept the new network settings"
}

// Recover reverts a network change that was not confirmed in time, at startup: this program exited midway.
func (m *Manager) Recover() {
	if _, err := os.Stat(netBackup); err == nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.net.restoreFiles()
	}
}

func (n *network) restoreFiles() {
	files, _ := filepath.Glob(netplanDir + "/*.yaml")
	old, err := os.ReadDir(netBackup)
	if err != nil || len(old) == 0 {
		return
	}
	for _, f := range files {
		_ = os.Remove(f)
	}
	if err := copyDir(netBackup, netplanDir); err != nil {
		slog.Error("restore network", "err", err)
		return
	}
	_ = os.RemoveAll(netBackup)
	err = sys.Run(context.Background(), "netplan", "apply")
	slog.Warn("network restored", "err", err)
}

// copyDir copies the .yaml files in a directory; netplan files may hold Wi-Fi passwords, so only root can read them.
func copyDir(from, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	files, err := filepath.Glob(from + "/*.yaml")
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(to, filepath.Base(f)), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}
