package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"

	"yesnas/internal/sys"
)

// DaemonFile is Docker's config file.
const DaemonFile = "/etc/docker/daemon.json"

// ipv6Range is the internal address range the default network uses once IPv6 is enabled.
const ipv6Range = "fd6e:6173::/64"

// Daemon is the Docker settings managed by YesNAS; other content in the config file is left alone.
type Daemon struct {
	Mirrors     []string `json:"mirrors"`
	LogDriver   string   `json:"logDriver"` // json-file / journald
	LogMax      string   `json:"logMax"`    // per-container log limit, such as 50m; empty means unlimited
	Subnet      string   `json:"subnet"`    // default network, such as 172.17.0.0/16; empty lets Docker decide
	IPv6        bool     `json:"ipv6"`
	LiveRestore bool     `json:"liveRestore"`
}

// ReadDaemon reads the settings from the config file.
func ReadDaemon(b []byte) (Daemon, error) {
	var raw struct {
		Mirrors     []string          `json:"registry-mirrors"`
		LogDriver   string            `json:"log-driver"`
		LogOpts     map[string]string `json:"log-opts"`
		BIP         string            `json:"bip"`
		IPv6        bool              `json:"ipv6"`
		LiveRestore bool              `json:"live-restore"`
	}
	if len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, &raw); err != nil {
			return Daemon{}, err
		}
	}
	d := Daemon{Mirrors: append([]string{}, raw.Mirrors...), LogDriver: raw.LogDriver, LogMax: raw.LogOpts["max-size"], IPv6: raw.IPv6, LiveRestore: raw.LiveRestore}
	for i, m := range d.Mirrors {
		d.Mirrors[i] = strings.TrimRight(m, "/")
	}
	if d.LogDriver == "" {
		d.LogDriver = "json-file"
	}
	if p, err := netip.ParsePrefix(raw.BIP); err == nil {
		d.Subnet = p.Masked().String()
	}
	return d, nil
}

func (d Daemon) check() error {
	for _, m := range d.Mirrors {
		u, err := url.Parse(m)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("Invalid registry mirror: " + m)
		}
	}
	if d.LogDriver != "json-file" && d.LogDriver != "journald" {
		return errors.New("Unsupported log driver")
	}
	if !slices.Contains([]string{"", "10m", "50m", "100m", "500m"}, d.LogMax) {
		return errors.New("Invalid log size limit")
	}
	if d.Subnet != "" {
		p, err := netip.ParsePrefix(d.Subnet)
		if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() < 8 || p.Bits() > 28 {
			return errors.New("Enter a private subnet, such as 172.17.0.0/16")
		}
	}
	return nil
}

// merge changes only the items that differ from now; other content the user wrote is kept as is. restart says whether Docker must restart for it to take effect.
func (d Daemon) merge(old []byte) (out []byte, restart bool, err error) {
	was, err := ReadDaemon(old)
	if err != nil {
		return nil, false, errors.New(DaemonFile + " isn't formatted correctly. Fix it first")
	}
	all := map[string]any{}
	if len(bytes.TrimSpace(old)) > 0 {
		if err := json.Unmarshal(old, &all); err != nil {
			return nil, false, err
		}
	}
	set := func(key string, v any, on bool) {
		if on {
			all[key] = v
		} else {
			delete(all, key)
		}
	}
	// these take effect on reload; write them out explicitly when turning them off, since Docker keeps the old value for omitted items
	if !slices.Equal(d.Mirrors, was.Mirrors) {
		all["registry-mirrors"] = append([]string{}, d.Mirrors...)
	}
	if d.LiveRestore != was.LiveRestore {
		all["live-restore"] = d.LiveRestore
	}
	if d.LogDriver != was.LogDriver || d.LogMax != was.LogMax {
		restart = true
		set("log-driver", d.LogDriver, d.LogDriver != "json-file")
		opts, _ := all["log-opts"].(map[string]any)
		if d.LogDriver != was.LogDriver || opts == nil {
			opts = map[string]any{} // options differ between the various ways, so they are not shared
		}
		delete(opts, "max-size")
		if d.LogDriver == "json-file" && d.LogMax != "" {
			opts["max-size"] = d.LogMax
		}
		set("log-opts", opts, len(opts) > 0)
	}
	if d.Subnet != was.Subnet {
		restart = true
		p, _ := netip.ParsePrefix(d.Subnet)
		set("bip", fmt.Sprintf("%s/%d", p.Masked().Addr().Next(), p.Bits()), d.Subnet != "")
	}
	if d.IPv6 != was.IPv6 {
		restart = true
		set("ipv6", true, d.IPv6)
		set("fixed-cidr-v6", ipv6Range, d.IPv6)
	}
	out, err = json.MarshalIndent(all, "", "  ")
	return append(out, '\n'), restart, err
}

// docker writes the config and applies it; if Docker rejects it or fails to start, the original file is restored.
func docker(ctx context.Context, d Daemon) error {
	if err := d.check(); err != nil {
		return err
	}
	old, err := os.ReadFile(DaemonFile)
	existed := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	next, restart, err := d.merge(old)
	if err != nil {
		return err
	}
	if was, _ := ReadDaemon(old); reflect.DeepEqual(was, d) {
		return nil
	}
	if err := os.MkdirAll("/etc/docker", 0o755); err != nil {
		return err
	}
	tmp := DaemonFile + ".yesnas"
	if err := os.WriteFile(tmp, next, 0o644); err != nil {
		return err
	}
	defer os.Remove(tmp)
	if out, err := exec.CommandContext(ctx, "dockerd", "--validate", "--config-file", tmp).CombinedOutput(); err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return errors.New("Docker rejected this setting: " + lines[len(lines)-1])
	}
	if err := os.Rename(tmp, DaemonFile); err != nil {
		return err
	}
	how := "reload"
	if restart {
		how = "restart"
	}
	if err = sys.Run(ctx, "systemctl", how, "docker.service"); err == nil {
		return nil
	}
	if existed {
		_ = os.WriteFile(DaemonFile, old, 0o644)
	} else {
		_ = os.Remove(DaemonFile)
	}
	_ = sys.Run(ctx, "systemctl", "reset-failed", "docker.service")
	_ = sys.Run(ctx, "systemctl", how, "docker.service")
	return fmt.Errorf("Docker couldn't start with the new settings, so they were reverted: %w", err)
}
