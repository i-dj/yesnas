package pools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// mediumMark in the boot file's GRUB settings is replaced with the ID of the drive's own system partition when installing:
// GRUB isn't always told which drive it was started from, and would then start the system on the first drive with YesNAS on it,
// such as a USB stick still plugged in or a drive with an older install. See make-usb.sh.
const mediumMark = "@@YESNAS-MEDIUM@@"

var fatID = regexp.MustCompile(`^[0-9A-F]{4}-[0-9A-F]{4}$`)

// pinnedBoot writes a copy of the boot file that starts the system on sysDev only, and returns its path.
func pinnedBoot(ctx context.Context, efi, sysDev string) (string, error) {
	out, err := exec.CommandContext(ctx, "blkid", "-p", "-s", "UUID", "-o", "value", sysDev).Output()
	id := strings.TrimSpace(string(out))
	if err != nil || !fatID.MatchString(id) {
		return "", fmt.Errorf("Couldn't read the ID of %s", sysDev)
	}
	b, err := os.ReadFile(efi)
	if err != nil {
		return "", err
	}
	if bytes.Count(b, []byte(mediumMark)) != 1 {
		return "", errors.New("The boot USB is missing its boot file. Write it again.")
	}
	// same length, so the archive in the boot file stays whole
	b = bytes.Replace(b, []byte(mediumMark), []byte(id+strings.Repeat(" ", len(mediumMark)-len(id))), 1)
	f, err := os.CreateTemp("/run", "yesnas-boot-")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.Write(b); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
