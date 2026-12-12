package system

import (
	"os"
	"strings"
)

// LiveStorage is where the USB stick system keeps changes for this boot, written under /run/live by the boot script:
// empty means not a USB stick system or already on a storage pool; temporary means in memory only; unavailable means a storage pool was set but not found;
// pending means already saved to a storage pool and takes effect after a reboot.
func LiveStorage() string {
	b, err := os.ReadFile("/run/live/yesnas-storage-status")
	if err != nil {
		return ""
	}
	state, _, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	if state == "active" {
		return ""
	}
	if _, err := os.Stat("/run/live/yesnas-persist-pending"); err == nil {
		return "pending"
	}
	if state == "unavailable" {
		return state
	}
	return "temporary"
}
