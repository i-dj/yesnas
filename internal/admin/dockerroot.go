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

// readContainerd reads the containerd config. Docker's own packages ship the file, Ubuntu's and Debian's don't: containerd then uses its defaults,
// and a file with only the version keeps them.
func readContainerd(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return []byte("version = 2\n"), nil
	}
	return b, err
}

// engineUnit is the systemd drop-in config: wait for the directory to mount, and do not start if the marker is not visible.
func engineUnit(dir string) []byte {
	return fmt.Appendf(nil, "# YesNAS: the Docker data folder is %s\n[Unit]\nRequiresMountsFor=%s\n\n[Service]\nExecStartPre=/usr/bin/test -e %s\n", dir, dir, filepath.Join(dir, EngineMarker)) // i18n:skip
}

type saved struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
	Had  bool   `json:"had"`
}

func keep(path string) saved {
	b, err := os.ReadFile(path)
	return saved{path, b, err == nil}
}

func (s saved) restore() {
	if s.Had {
		_ = os.WriteFile(s.Path, s.Data, 0o644)
	} else {
		_ = os.Remove(s.Path)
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

// engineFiles are the files that say where Docker and containerd keep their data.
type engineFiles struct {
	daemon, containerd string
	units              map[string]string
}

var systemEngine = engineFiles{DaemonFile, containerdConfig, engineUnits}

func (f engineFiles) backup() []saved {
	out := []saved{keep(f.daemon), keep(f.containerd)}
	for _, u := range f.units {
		out = append(out, keep(u))
	}
	return out
}

// set writes the folder dir into all of them (empty restores the system default). On an error the caller puts back the backup.
func (f engineFiles) set(ctx context.Context, dir string) error {
	conf, err := readContainerd(f.containerd)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(f.daemon)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	dockerDir, ctrDir := "", ""
	if dir != "" {
		dockerDir, ctrDir = filepath.Join(dir, "docker"), filepath.Join(dir, "containerd")
	}
	daemon, err := withDataRoot(old, dockerDir)
	if err != nil {
		return err
	}
	for _, d := range []string{filepath.Dir(f.daemon), filepath.Dir(f.containerd)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	tmp := f.daemon + ".yesnas"
	if err := os.WriteFile(tmp, daemon, 0o644); err != nil {
		return err
	}
	defer os.Remove(tmp)
	if out, err := exec.CommandContext(ctx, "dockerd", "--validate", "--config-file", tmp).CombinedOutput(); err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return errors.New("Docker rejected this setting: " + lines[len(lines)-1])
	}
	if err := os.WriteFile(f.containerd, withContainerdRoot(conf, ctrDir), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(f.daemon, daemon, 0o644); err != nil {
		return err
	}
	for _, u := range f.units {
		if dir == "" {
			if err := os.Remove(u); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(u), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(u, engineUnit(dir), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// markEngine creates the folder for Docker's data with the marker in it. Everyone can enter it and see the marker; the data inside is readable only by root.
func markEngine(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, EngineMarker), []byte("Docker data folder of YesNAS. Do not delete.\n"), 0o644) // i18n:skip
}

// dockerRoot makes Docker start over in dir (empty restores the system default), for when its data can't be found any more. EngineMover takes the data along.
func dockerRoot(ctx context.Context, dir string) error {
	if err := checkEngine(dir); err != nil {
		return err
	}
	if dir != "" {
		if err := markEngine(dir); err != nil {
			return err
		}
		for _, d := range []string{"docker", "containerd"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0o710); err != nil {
				return err
			}
		}
	}
	backup := systemEngine.backup()
	undo := func() {
		for _, b := range backup {
			b.restore()
		}
	}
	if err := systemEngine.set(ctx, dir); err != nil {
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
