package pools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// bootLabel names the firmware boot entry of the drive YesNAS is installed on.
const bootLabel = "YesNAS"

var (
	bootEntry = regexp.MustCompile(`^Boot([0-9A-Fa-f]{4})\*?\s+(.*?)(\t|$)`)
	bootOrder = regexp.MustCompile(`^BootOrder:\s*([0-9A-Fa-f]{4})`)
)

// bootFirst makes the drive holding efiDev the one the computer starts from, now and after: a USB stick still plugged in,
// or another drive with an older YesNAS on it, would otherwise be started from whenever the firmware prefers it.
// It only logs failures: the system is installed either way, and the firmware's boot menu can still pick the drive.
func bootFirst(ctx context.Context, efiDev string) {
	if err := setBootFirst(ctx, efiDev); err != nil {
		slog.Warn("make the installed drive start first", "dev", efiDev, "err", err)
	}
}

func setBootFirst(ctx context.Context, efiDev string) error {
	if _, err := os.Stat("/sys/firmware/efi"); err != nil {
		return errors.New("not started with UEFI")
	}
	name := filepath.Base(efiDev)
	n, err := os.ReadFile("/sys/class/block/" + name + "/partition")
	if err != nil {
		return err
	}
	dev, err := filepath.EvalSymlinks("/sys/class/block/" + name)
	if err != nil {
		return err
	}
	disk := filepath.Base(filepath.Dir(dev))
	out, err := exec.CommandContext(ctx, "efibootmgr").Output()
	if err != nil {
		return fmt.Errorf("efibootmgr: %w", err)
	}
	// entries made by an earlier install, here or for another drive, would leave two with the same name
	for line := range strings.Lines(string(out)) {
		if m := bootEntry.FindStringSubmatch(strings.TrimSpace(line)); m != nil && strings.TrimSpace(m[2]) == bootLabel {
			if err := run(ctx, "efibootmgr", "--quiet", "--bootnum", m[1], "--delete-bootnum"); err != nil {
				return err
			}
		}
	}
	// a new entry goes first in the boot order
	made, err := exec.CommandContext(ctx, "efibootmgr", "--create", "--disk", "/dev/"+disk, "--part", strings.TrimSpace(string(n)),
		"--label", bootLabel, "--loader", `\EFI\BOOT\BOOTX64.EFI`).CombinedOutput()
	if err != nil {
		return fmt.Errorf("efibootmgr --create: %s", strings.TrimSpace(string(made)))
	}
	for line := range strings.Lines(string(made)) {
		if m := bootOrder.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			// some firmware puts a removable drive back in front after a restart; the next start uses this one anyway
			return run(ctx, "efibootmgr", "--quiet", "--bootnext", m[1])
		}
	}
	return errors.New("the new boot entry isn't in the boot order")
}
