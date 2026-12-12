package shares

import (
	"os"
	"os/user"
	"strings"

	"yesnas/internal/storage"
)

// Live says it is a USB-stick system: the system drive is only in memory (or a hidden folder in a storage pool) and cannot hold files.
func Live() bool {
	_, err := os.Stat("/run/live/yesnas-storage-status")
	return err == nil
}

// Kept is the storage pool the USB-stick system is saved in, empty if none.
func Kept() string { return storage.KeptPool() }

// Owner says name is the administrator created at the first setup of the USB-stick system: the system account running the program (uid 1000) has the same name.
// Right after setup and before a restart, the system account is not renamed yet, so the recorded name is used.
func Owner(name string) bool {
	if !Live() || name == "" {
		return false
	}
	if b, err := os.ReadFile("/etc/yesnas/account"); err == nil && strings.EqualFold(strings.TrimSpace(string(b)), name) {
		return true
	}
	x, err := user.LookupId("1000")
	return err == nil && strings.EqualFold(x.Username, name)
}
