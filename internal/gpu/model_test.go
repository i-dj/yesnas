package gpu

import (
	"os"
	"testing"
)

func TestModelOf(t *testing.T) {
	for _, c := range []struct{ vendor, device, want string }{
		{"Intel Corporation", "Alder Lake-UP3 GT2 [UHD Graphics]", "Intel UHD Graphics"},
		{"NVIDIA Corporation", "AD104 [GeForce RTX 4070]", "NVIDIA GeForce RTX 4070"},
		{"Advanced Micro Devices, Inc. [AMD/ATI]", "Navi 23 [Radeon RX 6600/6600 XT/6600M]", "AMD Radeon RX 6600/6600 XT/6600M"},
		{"Intel Corporation", "Device 46d1", "Intel Device 46d1"},
	} {
		if got := modelOf(c.vendor, c.device); got != c.want {
			t.Errorf("%s / %s: got %q, want %q", c.vendor, c.device, got, c.want)
		}
	}
}

func TestLinkOf(t *testing.T) {
	dir := t.TempDir()
	put := func(name, v string) { _ = os.WriteFile(dir+"/"+name, []byte(v+"\n"), 0o644) }
	put("current_link_speed", "16.0 GT/s PCIe")
	put("current_link_width", "16")
	if got := linkOf(dir); got != "PCIe 4.0 ×16" {
		t.Errorf("got %q", got)
	}
	// graphics built into the processor report no link
	put("current_link_speed", "Unknown")
	put("current_link_width", "0")
	if got := linkOf(dir); got != "" {
		t.Errorf("built-in graphics: got %q", got)
	}
}
