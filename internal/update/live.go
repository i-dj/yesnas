package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// When booted from a USB stick or memory (live-boot), the program in the image runs on a layer in memory, and changes may not persist:
// when the system is saved to a storage pool, changes stay with the system; when not saved, a reboot goes back to the version on the USB stick.
// So on upgrade a copy of the installation package is saved to the YesNAS partition of the boot drive, and Boot compares versions at startup and uses the newer one.

var (
	liveDir = "/run/live/medium"
	// the boot drive's data partition. With toram boot the USB stick is remounted at /run/live/usb; see usb-medium.sh in the image
	drives = []string{"/run/live/usb", "/run/live/medium"}
	// the image itself (the read-only layer), to find the original program in it
	images  = "/run/live/rootfs/*/usr/local/lib/yesnas"
	storage = "/run/live/yesnas-storage-status"
	// only a program installed here is saved to the boot drive on update; replaced by a temporary directory in tests
	keepFor = Dir
	isVFAT  = func(dir string) bool {
		out, _ := exec.Command("findmnt", "-no", "FSTYPE", "--mountpoint", dir).Output()
		return strings.TrimSpace(string(out)) == "vfat"
	}
	remount = func(dir, mode string) error {
		if out, err := exec.Command("mount", "-o", "remount,"+mode, dir).CombinedOutput(); err != nil {
			return errors.New(strings.TrimSpace(string(out)))
		}
		return nil
	}
)

// the installation package saved on the boot drive and its signed release notes
const (
	keepDir  = "yesnas"
	keepPkg  = "update.tar.gz"
	keepInfo = "update.json"
)

// Live says whether it booted from a USB stick or memory.
func Live() bool {
	_, err := os.Stat(liveDir)
	return err == nil
}

// Persistent says whether the system's changes are saved to a storage pool.
func Persistent() bool {
	b, _ := os.ReadFile(storage)
	return strings.HasPrefix(string(b), "active ")
}

// Keeps says whether the new version persists after an update and reboot. False only when running from memory, changes are not saved, and the boot drive cannot be written.
func Keeps() bool {
	if !Live() || Persistent() {
		return true
	}
	_, err := bootDrive()
	return err == nil
}

// bootDrive is the writable boot drive data partition.
func bootDrive() (string, error) {
	for _, d := range drives {
		if _, err := os.Stat(filepath.Join(d, "live", "filesystem.squashfs")); err != nil {
			continue
		}
		if isVFAT(d) {
			return d, nil
		}
	}
	return "", errors.New("No writable boot drive found")
}

// writable temporarily makes the boot drive writable and makes it read-only again afterwards.
func writable(drive string, do func() error) (err error) {
	if err := remount(drive, "rw"); err != nil {
		return fmt.Errorf("Couldn't make the boot drive writable: %w", err)
	}
	defer func() {
		if e := remount(drive, "ro"); e != nil {
			err = errors.Join(err, fmt.Errorf("Couldn't make the boot drive read-only again: %w", e))
		}
	}()
	return do()
}

// save saves the installation package and signed release notes to the boot drive, replacing what was saved last time.
func save(pkg string, s Signed) error {
	drive, err := bootDrive()
	if err != nil {
		return err
	}
	info, err := json.Marshal(s)
	if err != nil {
		return err
	}
	dir := filepath.Join(drive, keepDir)
	return writable(drive, func() error {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		// delete the old one first: the USB stick only has room for one
		_ = os.Remove(filepath.Join(dir, keepInfo))
		_ = os.Remove(filepath.Join(dir, keepPkg))
		src, err := os.Open(pkg)
		if err != nil {
			return err
		}
		defer src.Close()
		if err := writeFile(filepath.Join(dir, keepPkg), src); err != nil {
			return err
		}
		// write the release notes last: they are used at boot only when both exist
		if err := writeFile(filepath.Join(dir, keepInfo), strings.NewReader(string(info))); err != nil {
			return err
		}
		return syncDir(dir)
	})
}

// forget deletes the installation package saved on the boot drive.
func forget(drive string) error {
	dir := filepath.Join(drive, keepDir)
	return writable(drive, func() error {
		_ = os.Remove(filepath.Join(dir, keepInfo))
		_ = os.Remove(filepath.Join(dir, keepPkg))
		return syncDir(dir)
	})
}

func writeFile(path string, r io.Reader) error {
	tmp := path + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		if strings.Contains(err.Error(), "no space") {
			return errors.New("Not enough space on the boot drive")
		}
	}
	return err
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Boot is run by the root component at boot, before YesNAS starts, so dir holds the newest version it can find:
//   - if the original one in the image is newer than the one in dir (a new USB stick was used, the storage pool still has the old program): use the one in the image;
//   - if the installation package saved on the boot drive is newer than the one in dir (running from memory, the last update did not persist): install it;
//     if it is not newer than dir, delete it, as it is no longer useful.
func Boot(ctx context.Context, dir string) error {
	cur := buildOf(ctx, filepath.Join(dir, "yesnas"))
	if found, _ := filepath.Glob(images); len(found) > 0 {
		img := found[0]
		if b := buildOf(ctx, filepath.Join(img, "yesnas")); b > cur {
			if err := restore(img, dir); err != nil {
				return fmt.Errorf("Couldn't switch back to the program in the image: %w", err)
			}
			slog.Info("update: use programs from image", "from", cur, "to", b)
			cur = b
		}
	}
	drive, err := bootDrive()
	if err != nil {
		return nil // no usable boot drive, so no saved installation package
	}
	info, err := os.ReadFile(filepath.Join(drive, keepDir, keepInfo))
	if err != nil {
		return nil
	}
	pkg := filepath.Join(drive, keepDir, keepPkg)
	err = useSaved(ctx, info, pkg, dir, cur)
	if errors.Is(err, errOlder) {
		return forget(drive) // not newer than the current one; keeping it is useless
	}
	if err != nil {
		// a broken installation package is useless; delete it and download again at the next update check
		slog.Warn("update: saved package unusable, removing", "err", err)
		return errors.Join(err, forget(drive))
	}
	return nil
}

var errOlder = errors.New("not newer")

// useSaved verifies the release notes and installation package saved on the boot drive, and installs into dir if newer than cur.
func useSaved(ctx context.Context, info []byte, pkg, dir string, cur int64) error {
	var s Signed
	if err := json.Unmarshal(info, &s); err != nil {
		return err
	}
	m, err := s.Verify()
	if err != nil {
		return err
	}
	if m.Build <= cur {
		return errOlder
	}
	if err := installSaved(ctx, m, pkg, dir); err != nil {
		return err
	}
	slog.Info("update: installed saved package", "from", cur, "to", m.Build, "version", m.Version)
	return nil
}

// installSaved checks the installation package on the boot drive, then installs it into dir.
func installSaved(ctx context.Context, m Manifest, pkg, dir string) error {
	f, ok := m.File()
	if !ok {
		return errors.New("This version has no package for this device")
	}
	if err := checkFile(pkg, f); err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, ".update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	return apply(ctx, pkg, m.Build, work, dir)
}

// restore copies the original program from the image into dir.
func restore(img, dir string) error {
	work, err := os.MkdirTemp(dir, ".update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	for _, name := range Programs {
		src, err := os.Open(filepath.Join(img, name))
		if err != nil {
			return err
		}
		err = writeFile(filepath.Join(work, name), src)
		src.Close()
		if err == nil {
			err = os.Chmod(filepath.Join(work, name), 0o755)
		}
		if err != nil {
			return err
		}
	}
	return replace(work, dir)
}

// checkFile checks an installation package already on this machine: both size and sha256 must match.
func checkFile(path string, f File) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(in, maxSize+1))
	if err != nil {
		return err
	}
	if n > maxSize || (f.Size > 0 && n != f.Size) || hex.EncodeToString(h.Sum(nil)) != strings.ToLower(f.SHA256) {
		return errors.New("The package doesn't match the update information")
	}
	return nil
}
