package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"yesnas/internal/sys"
)

// EngineMarker is placed in the Docker data directory. If the storage holding the directory is not mounted, it is not visible, and Docker and containerd do not start,
// so they don't start over in an empty mount point and write images onto the system drive.
const EngineMarker = ".yesnas-engine"

const containerdConfig = "/etc/containerd/config.toml"

var engineUnits = map[string]string{
	"containerd.service": "/etc/systemd/system/containerd.service.d/yesnas-root.conf",
	"docker.service":     "/etc/systemd/system/docker.service.d/yesnas-root.conf",
}

// checkEngine accepts only simple absolute paths: spaces and quotes are hard to escape in systemd config and TOML.
func checkEngine(dir string) error {
	if dir == "" {
		return nil
	}
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || dir == "/" || strings.ContainsFunc(dir, func(r rune) bool { return r <= ' ' || strings.ContainsRune(`"'\%$:;`, r) }) {
		return errors.New("The folder can't contain spaces, quotes, or the characters % $ : ;")
	}
	if st, err := os.Stat(filepath.Dir(dir)); err != nil || !st.IsDir() {
		return errors.New("Couldn't find " + filepath.Dir(dir))
	}
	return nil
}

// withDataRoot changes data-root in daemon.json and leaves other content alone; when root is empty it is removed to use the system default.
func withDataRoot(old []byte, root string) ([]byte, error) {
	all := map[string]any{}
	if len(bytes.TrimSpace(old)) > 0 {
		if err := json.Unmarshal(old, &all); err != nil {
			return nil, errors.New(DaemonFile + " isn't formatted correctly. Fix it first")
		}
	}
	if root == "" {
		delete(all, "data-root")
	} else {
		all["data-root"] = root
	}
	out, err := json.MarshalIndent(all, "", "  ")
	return append(out, '\n'), err
}

var tomlRoot = regexp.MustCompile(`^\s*#?\s*root\s*=`)

// withContainerdRoot changes root at the top of the containerd config (before the first [table]); when root is empty it is commented out to use the system default.
func withContainerdRoot(old []byte, root string) []byte {
	lines := strings.Split(string(old), "\n")
	top := len(lines)
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			top = i
			break
		}
	}
	line := `#root = "/var/lib/containerd"`
	if root != "" {
		line = fmt.Sprintf("root = %q", root)
	}
	for i := range top {
		if tomlRoot.MatchString(lines[i]) {
			lines[i] = line
			return []byte(strings.Join(lines, "\n"))
		}
	}
	// no such line: put it after version, or at the very top if there is no version
	at := 0
	for i := range top {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "version") {
			at = i + 1
		}
	}
	lines = append(lines[:at], append([]string{line}, lines[at:]...)...)
	return []byte(strings.Join(lines, "\n"))
}

// engineUnit is the systemd drop-in config: wait for the directory to mount, and do not start if the marker is not visible.
func engineUnit(dir string) []byte {
	return fmt.Appendf(nil, "# YesNAS: the Docker data folder is %s\n[Unit]\nRequiresMountsFor=%s\n\n[Service]\nExecStartPre=/usr/bin/test -e %s\n", dir, dir, filepath.Join(dir, EngineMarker)) // i18n:skip
}

type saved struct {
	path string
	data []byte
	had  bool
}

func keep(path string) saved {
	b, err := os.ReadFile(path)
	return saved{path, b, err == nil}
}

func (s saved) restore() {
	if s.had {
		_ = os.WriteFile(s.path, s.data, 0o644)
	} else {
		_ = os.Remove(s.path)
	}
}

func restartEngine(ctx context.Context) error {
	if err := sys.Run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	_ = sys.Run(ctx, "systemctl", "reset-failed", "containerd.service", "docker.service")
	if err := sys.Run(ctx, "systemctl", "restart", "containerd.service"); err != nil {
		return err
	}
	return sys.Run(ctx, "systemctl", "restart", "docker.service")
}

// dockerRoot puts Docker and containerd data in dir (empty restores the system default). The old data stays where it was and is not moved.
func dockerRoot(ctx context.Context, dir string) error {
	if err := checkEngine(dir); err != nil {
		return err
	}
	conf, err := os.ReadFile(containerdConfig)
	if err != nil {
		return errors.New("Couldn't find " + containerdConfig)
	}
	old, err := os.ReadFile(DaemonFile)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	dockerDir, ctrDir := "", ""
	if dir != "" {
		dockerDir, ctrDir = filepath.Join(dir, "docker"), filepath.Join(dir, "containerd")
		// everyone can enter the directory itself and see the marker; the data inside is readable only by root
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for _, d := range []string{dockerDir, ctrDir} {
			if err := os.MkdirAll(d, 0o710); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(dir, EngineMarker), []byte("Docker data folder of YesNAS. Do not delete.\n"), 0o644); err != nil { // i18n:skip
			return err
		}
	}
	daemon, err := withDataRoot(old, dockerDir)
	if err != nil {
		return err
	}
	tmp := DaemonFile + ".yesnas"
	if err := os.WriteFile(tmp, daemon, 0o644); err != nil {
		return err
	}
	defer os.Remove(tmp)
	if out, err := exec.CommandContext(ctx, "dockerd", "--validate", "--config-file", tmp).CombinedOutput(); err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return errors.New("Docker rejected this setting: " + lines[len(lines)-1])
	}

	backup := []saved{keep(DaemonFile), keep(containerdConfig)}
	for _, f := range engineUnits {
		backup = append(backup, keep(f))
	}
	undo := func() {
		for _, b := range backup {
			b.restore()
		}
	}
	write := func() error {
		if err := os.WriteFile(containerdConfig, withContainerdRoot(conf, ctrDir), 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(DaemonFile, daemon, 0o644); err != nil {
			return err
		}
		for _, f := range engineUnits {
			if dir == "" {
				if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
					return err
				}
				continue
			}
			if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(f, engineUnit(dir), 0o644); err != nil {
				return err
			}
		}
		return nil
	}
	if err := write(); err != nil {
		undo()
		return err
	}
	if err := restartEngine(ctx); err != nil {
		undo()
		_ = restartEngine(ctx)
		return fmt.Errorf("Docker couldn't start in the new folder, so it was switched back: %w", err)
	}
	return nil
}

// startEngine starts Docker after storage is mounted: at boot the directory is not yet mounted, and Docker would give up because it cannot see the marker.
func startEngine(ctx context.Context) error {
	_ = sys.Run(ctx, "systemctl", "reset-failed", "containerd.service", "docker.service")
	if err := sys.Run(ctx, "systemctl", "start", "containerd.service"); err != nil {
		return err
	}
	return sys.Run(ctx, "systemctl", "start", "docker.service")
}
