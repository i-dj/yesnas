package system

import "testing"

func TestAllUpdates(t *testing.T) {
	on := "Unattended-Upgrade::Allowed-Origins \"\";\nUnattended-Upgrade::Allowed-Origins:: \"${distro_id}:${distro_codename}\";\nUnattended-Upgrade::Allowed-Origins:: \"${distro_id}:${distro_codename}-security\";\nUnattended-Upgrade::Allowed-Origins:: \"${distro_id}:${distro_codename}-updates\";\n"
	off := "Unattended-Upgrade::Allowed-Origins:: \"${distro_id}:${distro_codename}-security\";\nUnattended-Upgrade::Allowed-Origins:: \"${distro_id}ESMApps:${distro_codename}-apps-security\";\n"
	if !allUpdates(on) {
		t.Error("regular updates listed but not found")
	}
	if allUpdates(off) {
		t.Error("only security listed but regular updates found")
	}
}
