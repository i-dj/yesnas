package pools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"yesnas/internal/i18n"

	"yesnas/internal/own"
)

const (
	mountRoot = "/mnt"
	unitDir   = "/etc/systemd/system"
	unitMark  = "# Managed by YesNAS\n" // written into the config file
	keyDir    = "/etc/yesnas/keys"
)

func (t *target) keyFile() string    { return filepath.Join(keyDir, t.uuid) }
func (t *target) mapper() string     { return "yesnas-" + t.uuid[:8] }
func (t *target) unlockUnit() string { return "yesnas-unlock-" + t.uuid[:8] + ".service" }

// device is the device the file system is on; encrypted ones must be unlocked first.
func (t *target) device() string {
	if t.enc {
		return "/dev/mapper/" + t.mapper()
	}
	return "/dev/disk/by-uuid/" + t.uuid
}

// unlock unlocks with the key saved on this machine, and writes a service that unlocks automatically at boot, without changing crypttab.
func (t *target) unlock(ctx context.Context) error {
	if t.inner != "" {
		if _, err := os.Stat(t.device()); err != nil {
			return errors.New("Already unlocked by another program. Close it first.")
		}
		return nil
	}
	if _, err := os.Stat(t.keyFile()); err != nil {
		return errors.New("This NAS doesn't have the key for this encrypted pool")
	}
	out, err := exec.CommandContext(ctx, "systemd-escape", "--path", "--suffix=device", "/dev/disk/by-uuid/"+t.uuid).Output()
	if err != nil {
		return err
	}
	dev := strings.TrimSpace(string(out))
	// mounting happens early in boot, so there must be no default dependencies, otherwise they wait on each other
	body := fmt.Sprintf(`%s[Unit]
Description=Unlock YesNAS pool %s
DefaultDependencies=no
BindsTo=%s
After=%s
Conflicts=umount.target
Before=umount.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/cryptsetup open --type luks --key-file %s /dev/disk/by-uuid/%s %s
ExecStop=/usr/sbin/cryptsetup close %s
`, unitMark, t.uuid, dev, dev, t.keyFile(), t.uuid, t.mapper(), t.mapper())
	if err := os.WriteFile(filepath.Join(unitDir, t.unlockUnit()), []byte(body), 0o644); err != nil {
		return err
	}
	own.Wrote(filepath.Join(unitDir, t.unlockUnit()))
	if err := run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err := run(ctx, "systemctl", "start", t.unlockUnit()); err != nil {
		return fmt.Errorf("Couldn't unlock: %w", err)
	}
	settle(ctx)
	return nil
}

func (t *target) lock(ctx context.Context) error {
	path := filepath.Join(unitDir, t.unlockUnit())
	if _, err := os.Stat(path); !t.enc || err != nil {
		return nil
	}
	if err := run(ctx, "systemctl", "stop", t.unlockUnit()); err != nil {
		return err
	}
	if _, err := os.Stat(t.device()); err == nil {
		return errors.New("In use. Stop the containers or programs using it first.")
	}
	err := os.Remove(path)
	own.Wrote(path)
	_ = run(ctx, "systemctl", "daemon-reload")
	return err
}

// mount writes a systemd mount unit for the storage pool, mounted automatically at boot; fstab is not changed.
func (m *Manager) mount(ctx context.Context, t *target) (_ string, err error) {
	needs := ""
	if t.enc {
		if err := t.unlock(ctx); err != nil {
			return "", err
		}
		defer func() {
			if err != nil { // if it did not mount, lock it again, so unlocked data is not left
				ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
				defer cancel()
				_ = t.lock(ctx)
			}
		}()
		needs = fmt.Sprintf("Requires=%s\nAfter=%s\n", t.unlockUnit(), t.unlockUnit())
		if t.fs == "" {
			out, _ := exec.CommandContext(ctx, "blkid", "-p", "-s", "TYPE", "-o", "value", t.device()).Output()
			t.fs = strings.TrimSpace(string(out))
		}
	}
	dir, err := m.dir(t)
	if err != nil {
		return "", err
	}
	kind, options := t.fs, "noatime"
	if t.usb() {
		options += "," + safe
	}
	switch t.fs {
	case "btrfs", "ext4", "ext3", "xfs", "f2fs":
	case "ntfs":
		kind = "ntfs3"
		fallthrough
	case "exfat", "vfat":
		options += fmt.Sprintf(",uid=%d,gid=%d", m.UID, m.GID)
	default:
		return "", fmt.Errorf("Can't mount %s", t.fs)
	}
	if t.usb() { // an external drive may not be plugged in at boot, and must not hold up booting
		options += ",nofail,x-systemd.device-timeout=10s"
	}
	unit, err := unitName(ctx, dir)
	if err != nil {
		return "", err
	}
	body := fmt.Sprintf("%s# pool %s\n[Unit]\nDescription=YesNAS pool %s\n%s\n[Mount]\nWhat=%s\nWhere=%s\nType=%s\nOptions=%s\n\n[Install]\nWantedBy=multi-user.target\n",
		unitMark, t.uuid, filepath.Base(dir), needs, t.device(), dir, kind, options)
	if err := os.WriteFile(filepath.Join(unitDir, unit), []byte(body), 0o644); err != nil {
		return "", err
	}
	err = run(ctx, "systemctl", "daemon-reload")
	if err == nil {
		err = run(ctx, "systemctl", "enable", "--now", unit)
	}
	if err != nil {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		_ = forget(clean, unit, dir)
		return "", fmt.Errorf("Couldn't mount. The file system may not have been shut down cleanly, or it is damaged: %w", err)
	}
	m.adopt(dir)
	return dir, nil
}

// safe are the mount options a USB drive gets: one brought from elsewhere may carry setuid programs or device files.
// Built-in pools are left alone: Docker and VMs may keep their data there and need both.
const safe = "nosuid,nodev"

// adopt gives YesNAS the top folder of a pool made elsewhere, which root owns, so files can be added there.
// Only that folder: what is already inside keeps its owner and permissions.
func (m *Manager) adopt(dir string) {
	var st syscall.Stat_t
	if syscall.Stat(dir, &st) != nil || st.Uid != 0 || m.UID == 0 {
		return
	}
	if err := os.Chown(dir, m.UID, m.GID); err != nil {
		slog.Warn("adopt pool folder", "dir", dir, "err", err)
	}
}

// AdoptMounted does the same for the pools YesNAS already mounted, such as those mounted by an earlier version.
func (m *Manager) AdoptMounted() {
	files, _ := filepath.Glob(unitDir + "/*.mount")
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil || !strings.HasPrefix(string(body), unitMark) {
			continue
		}
		_, rest, _ := strings.Cut(string(body), "\nWhere=")
		dir, _, _ := strings.Cut(rest, "\n")
		_, rest, _ = strings.Cut(string(body), "\nType=")
		kind, _, _ := strings.Cut(rest, "\n")
		switch kind {
		case "btrfs", "ext4", "ext3", "xfs", "f2fs":
			if mounted(dir) {
				m.adopt(dir)
			}
		case "vfat":
			// a version from December 2026 mounted the YesNAS partition of systems on other drives as if it were a storage pool; it is part of that system, so take it down
			_, rest, _ = strings.Cut(string(body), "\nWhat=")
			dev, _, _ := strings.Cut(rest, "\n")
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			if out, _ := exec.CommandContext(ctx, "blkid", "-s", "LABEL", "-o", "value", dev).Output(); strings.TrimSpace(string(out)) == "YesNAS" {
				err := forget(ctx, filepath.Base(f), dir)
				slog.Info("storage: unmounted a system partition", "dir", dir, "err", err)
				cancel()
				continue
			}
			cancel()
		}
	}
}

func mounted(dir string) bool {
	return exec.Command("mountpoint", "-q", dir).Run() == nil
}

// dir is the storage pool's mount directory: /mnt/pool1, /mnt/pool2 ..., allocated and recorded at the first mount,
// and unchanged after renaming, remounting and rebooting. The name is only a label and may contain spaces and all kinds of characters, so it is not suitable as a path.
func (m *Manager) dir(t *target) (string, error) {
	s := m.state(nil)
	if d := s.Dirs[t.uuid]; d != "" && available(d, t.uuid) {
		return d, nil
	}
	for n := s.Last + 1; n <= s.Last+100; n++ {
		if d := fmt.Sprintf("%s/pool%d", mountRoot, n); available(d, t.uuid) {
			m.state(func(s *state) { s.Last, s.Dirs[t.uuid] = n, d })
			return d, nil
		}
	}
	return "", errors.New("No available folder under /mnt")
}

// available means the directory can be used for this storage pool: no other mount unit holds it, and it does not exist or is empty.
func available(dir, uuid string) bool {
	unit, err := unitName(context.Background(), dir)
	if err != nil {
		return false
	}
	body, err := os.ReadFile(filepath.Join(unitDir, unit))
	if err == nil && !owns(body, uuid) || err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil || !info.IsDir() {
		return false
	}
	files, err := os.ReadDir(dir)
	return err == nil && len(files) == 0
}

// owns means the mount unit was written by this program for this storage pool; units from the first version have no pool line.
func owns(unit []byte, uuid string) bool {
	s := string(unit)
	return (strings.HasPrefix(s, unitMark) || strings.HasPrefix(s, i18n.OldManaged)) && (strings.Contains(s, "\n# pool "+uuid+"\n") || strings.Contains(s, "/by-uuid/"+uuid+"\n"))
}

// unmount unmounts the storage pool and deletes its mount unit (including ones that did not mount at boot). It touches only what this program mounted.
func unmount(ctx context.Context, t *target) error {
	units := map[string]string{} // directory → unit
	files, err := filepath.Glob(unitDir + "/*.mount")
	if err != nil {
		return err
	}
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil || !owns(body, t.uuid) {
			continue
		}
		_, rest, _ := strings.Cut(string(body), "\nWhere=")
		dir, _, _ := strings.Cut(rest, "\n")
		units[dir] = filepath.Base(f)
	}
	for _, dir := range t.mounts {
		if units[dir] == "" {
			return fmt.Errorf("%s wasn't mounted by YesNAS. Unmount it manually first.", dir)
		}
	}
	for _, dir := range t.mounts {
		if err := run(ctx, "umount", dir); err != nil {
			return fmt.Errorf("In use. Stop the containers or programs using it first: %w", err)
		}
	}
	for dir, unit := range units {
		if err := forget(ctx, unit, dir); err != nil {
			return err
		}
	}
	return t.lock(ctx)
}

// eject unmounts an external drive, and after flushing the cache makes the system release it, after which it can be unplugged directly.
func eject(ctx context.Context, t *target) error {
	if !t.usb() {
		return errors.New("Only USB drives can be ejected")
	}
	if err := unmount(ctx, t); err != nil {
		return err
	}
	_ = run(ctx, "sync")
	for _, m := range t.members {
		path := filepath.Join("/sys/block", m.disk.Kname, "device", "delete")
		if err := os.WriteFile(path, []byte("1"), 0o200); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("Unmounted, but couldn't disconnect %s. Wait a few seconds before unplugging: %w", m.disk.Kname, err)
		}
	}
	return nil
}

func forget(ctx context.Context, unit, dir string) error {
	err := run(ctx, "systemctl", "disable", "--now", unit)
	if e := os.Remove(filepath.Join(unitDir, unit)); err == nil {
		err = e
	}
	_ = run(ctx, "systemctl", "daemon-reload")
	_ = os.Remove(dir) // only deletes an empty directory
	return err
}

func unitName(ctx context.Context, dir string) (string, error) {
	out, err := exec.CommandContext(ctx, "systemd-escape", "--path", "--suffix=mount", dir).Output()
	return strings.TrimSpace(string(out)), err
}
