package gpu

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// bracket is the marketing name lspci gives in brackets, e.g. "Alder Lake-UP3 GT2 [UHD Graphics]".
var bracket = regexp.MustCompile(`\[([^\]]+)\]\s*$`)

var short = map[string]string{"Intel Corporation": "Intel", "NVIDIA Corporation": "NVIDIA", "Advanced Micro Devices, Inc. [AMD/ATI]": "AMD"}

// modelOf is a short name for a graphics card from lspci's vendor and device: the marketing name when there is one.
func modelOf(vendor, device string) string {
	if m := bracket.FindStringSubmatch(device); m != nil {
		device = m[1]
	}
	if s, ok := short[vendor]; ok {
		vendor = s
	}
	if vendor == "" || strings.HasPrefix(device, vendor) {
		return device
	}
	return vendor + " " + device
}

var (
	modelOnce sync.Once
	model     string
	slot      string // PCI address of that card, e.g. 0000:01:00.0
)

// Model is the name of this machine's graphics card, e.g. Intel UHD Graphics; an NVIDIA card comes first.
// Empty when lspci is missing or there is no card.
func Model() string {
	modelOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		b, _ := exec.CommandContext(ctx, "lspci", "-Dvmm").Output()
		for rec := range strings.SplitSeq(string(b), "\n\n") {
			f := map[string]string{}
			for l := range strings.Lines(rec) {
				if k, v, ok := strings.Cut(l, ":"); ok {
					f[k] = strings.TrimSpace(v)
				}
			}
			c := f["Class"]
			if !strings.Contains(c, "VGA") && !strings.Contains(c, "3D") && !strings.Contains(c, "Display") {
				continue
			}
			if m := modelOf(f["Vendor"], f["Device"]); model == "" || strings.HasPrefix(m, "NVIDIA") {
				model, slot = m, f["Slot"]
			}
		}
	})
	return model
}

// gens is the PCIe generation for each link speed the kernel reports.
var gens = map[string]string{"2.5": "1.0", "5.0": "2.0", "8.0": "3.0", "16.0": "4.0", "32.0": "5.0", "64.0": "6.0"}

// Link is how the card is connected, e.g. PCIe 4.0 ×16; empty for graphics built into the processor, which has no link.
func Link() string {
	Model()
	if slot == "" {
		return ""
	}
	return linkOf("/sys/bus/pci/devices/" + slot)
}

func linkOf(dir string) string {
	read := func(name string) string { b, _ := os.ReadFile(dir + "/" + name); return strings.TrimSpace(string(b)) }
	speed, _, _ := strings.Cut(read("current_link_speed"), " ")
	width := read("current_link_width")
	gen, ok := gens[speed]
	if !ok || width == "" || width == "0" {
		return ""
	}
	return "PCIe " + gen + " ×" + width
}

// noise is what processor names carry that says nothing about the model.
var noise = regexp.MustCompile(`\(R\)|\(TM\)|\(tm\)|^\d+(st|nd|rd|th) Gen |\s+CPU\b|\s+Processor\b|\s*@.*$|\s+\d+-Core\b`)

// cpuName is a short processor name, e.g. Intel Core i5-1235U from 12th Gen Intel(R) Core(TM) i5-1235U.
func cpuName(s string) string {
	return strings.Join(strings.Fields(noise.ReplaceAllString(strings.TrimSpace(s), "")), " ")
}

// CPU is this machine's processor name; empty when /proc/cpuinfo doesn't give one (such as some ARM boards).
func CPU() string {
	b, _ := os.ReadFile("/proc/cpuinfo")
	for l := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "model name" {
			return cpuName(v)
		}
	}
	return ""
}
