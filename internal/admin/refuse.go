package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"yesnas/internal/own"
)

// Everything done after the user says "it wasn't me" can be undone.

const (
	keptDir = "/var/lib/yesnas/kept" // key files seen before, used to restore them to how they were
	heldDir = "/var/lib/yesnas/held" // files replaced during handling, put back on undo
	maxKept = 1000
	keepMax = 1 << 20
)

func tag(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

func keptFile(path, digest string) string { return filepath.Join(keptDir, tag(path)+"-"+tag(digest)) }

func copyFile(ctx context.Context, from, to string) error {
	out, err := exec.CommandContext(ctx, "cp", "-aT", "--remove-destination", "--", from, to).CombinedOutput()
	if err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

// keepFiles keeps a copy of each key file so it can be restored if someone changes it later.
func keepFiles(ctx context.Context, files map[string]string) {
	if os.MkdirAll(keptDir, 0o700) != nil {
		return
	}
	have, _ := os.ReadDir(keptDir)
	n := len(have)
	for p, d := range files {
		to := keptFile(p, d)
		if _, err := os.Lstat(to); err == nil || n >= maxKept {
			continue
		}
		if i, err := os.Lstat(p); err != nil || i.Size() > keepMax {
			continue
		}
		// it may have changed again during the copy; keep it only if it matches
		if copyFile(ctx, p, to+".new") == nil && own.Digest(to+".new") == d && os.Rename(to+".new", to) == nil {
			n++
			continue
		}
		_ = os.Remove(to + ".new")
	}
}

func checkPath(p string) error {
	if filepath.Clean(p) != p || !own.Match(p) {
		return errors.New("File not found")
	}
	// the folder must not be a link, or the change would land elsewhere
	if dir, err := filepath.EvalSymlinks(filepath.Dir(p)); err != nil || dir != filepath.Dir(p) {
		return errors.New("File not found")
	}
	if n := filepath.Base(p); n == "yesnas-helper.service" || n == "yesnas-web.service" {
		return errors.New("This is a YesNAS service and can't be stopped")
	}
	return nil
}

func isUnit(p string) bool { return strings.HasPrefix(p, "/etc/systemd/system/") }

// reload makes the changed files take effect.
func reload(ctx context.Context, p string) {
	switch {
	case isUnit(p):
		_ = exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
	case strings.HasPrefix(p, "/etc/ssh/"):
		if exec.CommandContext(ctx, "sshd", "-t").Run() == nil {
			_ = exec.CommandContext(ctx, "systemctl", "try-reload-or-restart", "ssh").Run()
		}
	}
}

// fileUndo restores the file to how it was at digest; empty means the file did not exist then. The replaced file is kept and its ID returned; empty if there was none.
func fileUndo(ctx context.Context, p, digest string) (string, error) {
	if err := checkPath(p); err != nil {
		return "", err
	}
	cur := own.Digest(p)
	if cur == digest {
		return "", errors.New("It's already back to how it was")
	}
	from := keptFile(p, digest)
	if digest != "" {
		if _, err := os.Lstat(from); err != nil {
			return "", errors.New("There's no copy from before the change. Check this file yourself")
		}
	}
	id := ""
	if cur != "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		id = tag(p) + "-" + hex.EncodeToString(b) + "-"
		unit := filepath.Base(p)
		stop := isUnit(p) && digest == ""
		if stop && exec.CommandContext(ctx, "systemctl", "is-enabled", "--quiet", unit).Run() == nil {
			id += "e"
		}
		if stop && exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", unit).Run() == nil {
			id += "a"
		}
		if err := os.MkdirAll(heldDir, 0o700); err != nil {
			return "", err
		}
		if err := copyFile(ctx, p, filepath.Join(heldDir, id)); err != nil {
			return "", err
		}
		if stop {
			_ = exec.CommandContext(ctx, "systemctl", "disable", "--now", unit).Run()
		}
	}
	var err error
	if digest == "" {
		if err = os.Remove(p); errors.Is(err, os.ErrNotExist) {
			err = nil // already removed when the service was disabled
		}
	} else {
		err = copyFile(ctx, from, p)
	}
	if err != nil {
		return "", err
	}
	reload(ctx, p)
	return id, nil
}

var heldID = regexp.MustCompile(`^([0-9a-f]{16})-[0-9a-f]{8}-(e?a?)$`)

// fileRedo undoes fileUndo: it puts the replaced file back. An empty id means the file had already been deleted at that time.
func fileRedo(ctx context.Context, p, id string) error {
	if err := checkPath(p); err != nil {
		return err
	}
	if id == "" {
		err := os.Remove(p)
		reload(ctx, p)
		return err
	}
	m := heldID.FindStringSubmatch(id)
	if m == nil || m[1] != tag(p) {
		return errors.New("File not found")
	}
	if err := copyFile(ctx, filepath.Join(heldDir, id), p); err != nil {
		return err
	}
	reload(ctx, p)
	if unit := filepath.Base(p); isUnit(p) {
		if strings.Contains(m[2], "e") {
			_ = exec.CommandContext(ctx, "systemctl", "enable", unit).Run()
		}
		if strings.Contains(m[2], "a") {
			_ = exec.CommandContext(ctx, "systemctl", "start", unit).Run()
		}
	}
	return nil
}

// fileDiff is what changed in the file compared with digest; empty if the version from then was not kept.
func fileDiff(ctx context.Context, p, digest string) (string, error) {
	if err := checkPath(p); err != nil {
		return "", err
	}
	a, b := keptFile(p, digest), p
	for _, f := range []string{a, b} {
		if i, err := os.Lstat(f); err != nil || !i.Mode().IsRegular() || i.Size() > keepMax {
			return "", nil
		}
	}
	out, _ := exec.CommandContext(ctx, "diff", "-U2", a, b).Output()
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	lines = lines[min(2, len(lines)):] // the first two lines are file names
	if len(lines) > 200 {
		lines = append(lines[:200], "…")
	}
	return strings.Join(lines, "\n"), nil
}

// accountOff blocks or restores login for a system account. Its files are not touched.
func accountOff(ctx context.Context, name string, off bool) error {
	u, err := user.Lookup(name)
	if err != nil || strings.HasPrefix(name, "-") {
		return errors.New("Account not found")
	}
	if name == "root" || u.Uid == os.Getenv("YESNAS_UID") {
		return errors.New("The system needs this account, so it can't be disabled")
	}
	day := ""
	if off {
		day = "1" // expires on 2 January 1970, so neither password nor key can log in
	}
	if out, err := exec.CommandContext(ctx, "usermod", "-e", day, name).CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	// disconnect sessions already logged in; accounts sharing root's ID and system software accounts cannot be stopped this way
	if n, _ := strconv.Atoi(u.Uid); off && n >= 1000 {
		_ = exec.CommandContext(ctx, "loginctl", "terminate-user", name).Run()
	}
	return nil
}

// shutScript is the set of blocked ports: other devices cannot connect and existing connections are dropped; the machine itself is unaffected.
func shutScript(ports []int) (string, error) {
	if len(ports) > 64 {
		return "", errors.New("Too many ports")
	}
	var list []string
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return "", fmt.Errorf("Invalid port %d", p)
		}
		if s := fmt.Sprint(p); !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	s := `add chain inet yesnas shut { type filter hook prerouting priority -160; policy accept; }
flush chain inet yesnas shut
`
	if len(list) > 0 {
		s += "add rule inet yesnas shut iifname != \"lo\" fib daddr type local tcp dport { " + strings.Join(list, ", ") + " } drop\n"
	}
	return s, nil
}

func shut(ctx context.Context, ports []int) error {
	script, err := shutScript(ports)
	if err != nil {
		return err
	}
	if err := ensureTable(ctx); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Firewall: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
