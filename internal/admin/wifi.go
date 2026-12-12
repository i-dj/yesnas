package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/sys"
)

// Secret hides its content when logged.
type Secret string

func (Secret) String() string   { return "***" }
func (Secret) GoString() string { return "***" }

// Wifi is a wireless network found by scanning.
type Wifi struct {
	SSID   string `json:"ssid"`
	Signal int    `json:"signal"` // dBm; the closer to 0, the stronger
	Lock   string `json:"lock"`   // open, psk; other means unsupported enterprise authentication or legacy encryption
}

func wireless(iface string) bool {
	_, err := os.Stat("/sys/class/net/" + iface + "/phy80211")
	return err == nil && ifacePattern.MatchString(iface)
}

func scan(ctx context.Context, iface string) ([]Wifi, error) {
	if !wireless(iface) {
		return nil, errors.New("Wireless adapter not found")
	}
	_ = sys.Run(ctx, "ip", "link", "set", iface, "up")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for try := 0; ; try++ {
		out, err := exec.CommandContext(ctx, "iw", "dev", iface, "scan").CombinedOutput()
		if err == nil {
			return parseScan(string(out)), nil
		}
		if try == 4 || ctx.Err() != nil || !strings.Contains(string(out), "busy") { // wait a moment when the system is also scanning
			return nil, fmt.Errorf("Couldn't scan for networks: %s", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
		}
		time.Sleep(2 * time.Second)
	}
}

var escaped = regexp.MustCompile(`\\x[0-9a-fA-F]{2}`)

// Unescape restores Chinese and other characters that iw writes as \xNN.
func Unescape(s string) string {
	return escaped.ReplaceAllStringFunc(s, func(x string) string {
		n, _ := strconv.ParseUint(x[2:], 16, 8)
		return string([]byte{byte(n)})
	})
}

// parseScan reads iw's result and keeps only the strongest signal for networks with the same name.
func parseScan(text string) []Wifi {
	out := []Wifi{}
	var w Wifi
	private, keys := false, ""
	add := func() {
		switch {
		case strings.Contains(keys, "PSK") || strings.Contains(keys, "SAE"):
			w.Lock = "psk"
		case private || keys != "":
			w.Lock = "other"
		default:
			w.Lock = "open"
		}
		i := slices.IndexFunc(out, func(x Wifi) bool { return x.SSID == w.SSID })
		switch {
		case strings.Trim(w.SSID, "\x00") == "": // hidden network
		case i < 0:
			out = append(out, w)
		case out[i].Signal < w.Signal:
			out[i] = w
		}
	}
	for l := range strings.Lines(text) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), ": ")
		switch {
		case strings.HasPrefix(l, "BSS "):
			add()
			w, private, keys = Wifi{}, false, ""
		case k == "signal":
			f, _ := strconv.ParseFloat(strings.Fields(v + " 0")[0], 64)
			w.Signal = int(f)
		case strings.HasPrefix(l, "\tSSID: "):
			w.SSID = Unescape(strings.TrimSuffix(strings.TrimPrefix(l, "\tSSID: "), "\n"))
		case k == "capability":
			private = strings.Contains(v, "Privacy")
		case strings.Contains(k, "Authentication suites"):
			keys += " " + v
		}
	}
	add()
	slices.SortStableFunc(out, func(a, b Wifi) int { return b.Signal - a.Signal })
	return out
}

func wifiFile(iface string) string { return netplanDir + "/90-yesnas-" + iface + ".yaml" }

// wifiConfig is the netplan file for connecting to one wireless network. The password goes in the file rather than on the command line, so other users can't see it.
func wifiConfig(iface, ssid string, pass Secret) ([]byte, error) {
	odd := func(r rune) bool { return r < ' ' || r == 127 }
	if ssid == "" || len(ssid) > 32 || strings.ContainsFunc(ssid, odd) {
		return nil, errors.New("Invalid wireless network name")
	}
	if n := len(pass); n != 0 && (n < 8 || n > 63 || strings.ContainsFunc(string(pass), func(r rune) bool { return odd(r) || r > 126 })) {
		return nil, errors.New("Wi-Fi passwords are 8–63 letters, numbers, or symbols")
	}
	point := object{}
	if pass != "" {
		point["password"] = string(pass)
	}
	b, err := json.Marshal(object{ssid: point}) // JSON is also valid YAML
	return fmt.Appendf(nil, "network:\n  version: 2\n  wifis:\n    %s:\n      dhcp4: true\n      optional: true\n      access-points: %s\n", iface, b), err
}

// setWifi switches to a wireless network; when config is empty it disconnects and forgets it. The address returns to automatic.
func setWifi(ctx context.Context, iface string, config []byte) error {
	if err := os.Remove(wifiFile(iface)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// ones set during system install are written in other files
	if hint, ok := origin(netplanDir, iface); ok {
		if err := sys.Run(ctx, "netplan", "set", "--origin-hint", hint, "wifis."+iface+"=null"); err != nil {
			return err
		}
	}
	if config == nil {
		return nil
	}
	return os.WriteFile(wifiFile(iface), config, 0o600)
}
