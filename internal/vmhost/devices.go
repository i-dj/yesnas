package vmhost

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Device is hardware that can be passed through to a VM. PCI devices are grouped by IOMMU group, and a whole group is passed through together.
type Device struct {
	ID   string `json:"id"`   // pci:address/model/drive serial number, or usb:model/serial number
	Kind string `json:"kind"` // disk net gpu audio usb other
	Name string `json:"name"`
	Busy string `json:"busy"` // why it cannot be passed through now
}

const (
	pciDir = "/sys/bus/pci/devices/"
	usbDir = "/sys/bus/usb/devices/"
	vfio   = "vfio-pci"
)

var (
	addrOK  = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$`)
	idMatch = regexp.MustCompile(`^(pci:[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]|usb:[0-9a-f]{4}:[0-9a-f]{4})/`)
)

func IsPCI(id string) bool { return strings.HasPrefix(id, "pci:") }

func read(path ...string) string {
	b, _ := os.ReadFile(filepath.Join(path...))
	return strings.TrimSpace(string(b))
}

func names(dir string) (out []string) {
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		out = append(out, e.Name())
	}
	return out
}

// Same compares two devices; a drive already given to a VM cannot have its serial number read, so only the rest is compared.
func Same(a, b string) bool {
	if a == b {
		return true
	}
	x, y := strings.SplitN(a, "/", 3), strings.SplitN(b, "/", 3)
	return IsPCI(a) && len(x) == 3 && len(y) == 3 && x[0] == y[0] && x[1] == y[1] && (x[2] == "" || y[2] == "")
}

/* —— Listing —— */

func Devices(ctx context.Context) []Device {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out := []Device{}
	label := map[string]string{}
	b, _ := exec.CommandContext(ctx, "lspci", "-Dvmm").Output()
	for rec := range strings.SplitSeq(string(b), "\n\n") {
		f := map[string]string{}
		for l := range strings.Lines(rec) {
			if k, v, ok := strings.Cut(l, ":"); ok {
				f[k] = strings.TrimSpace(v)
			}
		}
		label[f["Slot"]] = strings.TrimSpace(f["Vendor"] + " " + f["Device"])
	}
	for _, a := range names(pciDir) {
		g := functions(a)
		kind := pciKind(a)
		if len(g) == 0 || g[0] != a || kind == "" || !passable(g) {
			continue
		}
		name := read(pciDir, a, "nvme", first(names(filepath.Join(pciDir, a, "nvme"))), "model")
		if name == "" {
			name = label[a]
		}
		out = append(out, Device{ID: pciID(a), Kind: kind, Name: name, Busy: pciBusy(g)})
	}
	label = map[string]string{}
	b, _ = exec.CommandContext(ctx, "lsusb").Output()
	for l := range strings.Lines(string(b)) { // Bus 003 Device 002: ID 8087:0033 Intel Corp. AX211 Bluetooth
		if f := strings.Fields(l); len(f) > 6 {
			label[f[5]] = strings.Join(f[6:], " ")
		}
	}
	for _, d := range usbPorts() {
		id := usbID(d)
		if slices.ContainsFunc(out, func(x Device) bool { return x.ID == id }) {
			continue // two identical ones with no serial number cannot be told apart
		}
		name := strings.TrimSpace(read(usbDir, d, "manufacturer") + " " + read(usbDir, d, "product"))
		if name == "" {
			name = label[read(usbDir, d, "idVendor")+":"+read(usbDir, d, "idProduct")]
		}
		out = append(out, Device{ID: id, Kind: "usb", Name: name, Busy: busy(usbDir + d)})
	}
	return out
}

func first(l []string) string {
	if len(l) == 0 {
		return "-"
	}
	return l[0]
}

func pciID(a string) string {
	hex := func(f string) string { return strings.TrimPrefix(read(pciDir, a, f), "0x") }
	return "pci:" + a + "/" + hex("vendor") + ":" + hex("device") + "/" + read(pciDir, a, "nvme", first(names(filepath.Join(pciDir, a, "nvme"))), "serial")
}

func usbID(d string) string {
	return "usb:" + read(usbDir, d, "idVendor") + ":" + read(usbDir, d, "idProduct") + "/" + read(usbDir, d, "serial")
}

// usbPorts excludes hubs.
func usbPorts() (out []string) {
	for _, d := range names(usbDir) {
		if !strings.Contains(d, ":") && read(usbDir, d, "idVendor") != "" && read(usbDir, d, "bDeviceClass") != "09" {
			out = append(out, d)
		}
	}
	return out
}

func pciKind(a string) string {
	c := strings.TrimPrefix(read(pciDir, a, "class"), "0x")
	if len(c) < 4 {
		return ""
	}
	switch c[:2] {
	case "01":
		return "disk"
	case "02":
		return "net"
	case "03":
		return "gpu"
	case "04":
		return "audio"
	case "12":
		return "other"
	}
	if c[:4] == "0c03" {
		return "other"
	}
	return ""
}

// functions are the devices in the same IOMMU group, excluding PCI bridges; empty when there is no IOMMU.
func functions(a string) (out []string) {
	for _, x := range names(filepath.Join(pciDir, a, "iommu_group/devices")) {
		if !strings.HasPrefix(read(pciDir, x, "class"), "0x0604") {
			out = append(out, x)
		}
	}
	return out
}

// Functions are all the PCI addresses to give to the VM on passthrough.
func Functions(id string) []string {
	a, _, _ := strings.Cut(strings.TrimPrefix(id, "pci:"), "/")
	if !IsPCI(id) || !addrOK.MatchString(a) {
		return nil
	}
	return functions(a)
}

// passable excludes ones tied to motherboard functions, and ones that cannot be reset and cause problems after being returned.
func passable(g []string) bool {
	for _, a := range g {
		if pciKind(a) == "" || builtin(a, pciKind(a)) || strings.HasPrefix(a[5:], "00:") && read(pciDir, a, "reset_method") == "" {
			return false
		}
	}
	return len(g) > 0
}

// builtin is the graphics built into the processor: after i915 lets go the memory mapping remains, and as soon as the VM starts the whole NAS locks up and only a power cut helps.
func builtin(a, kind string) bool { return kind == "gpu" && strings.HasPrefix(a, "0000:00:") }

// Unsafe says why a VM cannot start with this hardware; ones added earlier must be blocked too.
func Unsafe(id string) error {
	for _, a := range Functions(id) {
		if builtin(a, pciKind(a)) {
			return errors.New("Passing through the built-in graphics would freeze the NAS. Remove it from the hardware first.")
		}
	}
	return nil
}

func driver(a string) string {
	p, _ := os.Readlink(filepath.Join(pciDir, a, "driver"))
	return filepath.Base(p)
}

func pciBusy(g []string) string {
	for _, a := range g {
		if s := busy(pciDir + a); s != "" {
			return s
		}
		if driver(a) == "nvme" && len(under("/sys/class/block", pciDir+a)) == 0 { // if it cannot be identified which drive it is, do not risk it
			return "In use by the NAS"
		}
	}
	return ""
}

// under are the items in class that belong to this device.
func under(class, dev string) (out []string) {
	root, err := filepath.EvalSymlinks(dev)
	if err != nil {
		return nil
	}
	for _, n := range names(class) {
		if p, err := filepath.EvalSymlinks(filepath.Join(class, n)); err == nil && strings.HasPrefix(p, root+"/") {
			out = append(out, n)
		}
	}
	return out
}

// busy checks whether the NAS is using its drive or network card.
func busy(dev string) string {
	mounts, _ := os.ReadFile("/proc/self/mountinfo")
	swaps, _ := os.ReadFile("/proc/swaps")
	for _, n := range under("/sys/class/block", dev) {
		used, _ := filepath.Glob("/sys/fs/btrfs/*/devices/" + n)
		if len(used) > 0 || len(names("/sys/class/block/"+n+"/holders")) > 0 || strings.Contains(string(swaps), "/dev/"+n+" ") ||
			strings.Contains(string(mounts), " "+read("/sys/class/block", n, "dev")+" ") || strings.Contains(string(mounts), " /dev/"+n+" ") {
			return "The NAS is using this drive"
		}
	}
	for _, n := range under("/sys/class/net", dev) {
		up, _ := filepath.Glob("/sys/class/net/" + n + "/upper_*")
		addrs := false
		if i, err := net.InterfaceByName(n); err == nil {
			l, _ := i.Addrs()
			addrs = slices.ContainsFunc(l, func(a net.Addr) bool {
				ip, ok := a.(*net.IPNet)
				return ok && !ip.IP.IsLinkLocalUnicast()
			})
		}
		if addrs || len(up) > 0 || read("/sys/class/net", n, "carrier") == "1" {
			return "The NAS uses it for its network connection"
		}
	}
	return ""
}

/* —— Handing to a VM, the following need root —— */

// idle opens the drive exclusively to confirm nobody is really using it.
func idle(dev string) error {
	if s := busy(dev); s != "" {
		return errors.New(s)
	}
	for _, n := range under("/sys/class/block", dev) {
		fd, err := unix.Open("/dev/"+n, unix.O_RDONLY|unix.O_EXCL|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.EBUSY) {
			return errors.New("The NAS is using this drive")
		}
		if err == nil {
			_ = unix.Close(fd)
		}
	}
	nodes := names(filepath.Join(dev, "drm"))
	if len(nodes) == 0 {
		return nil
	}
	fds, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	for _, f := range fds {
		if p, err := os.Readlink(f); err == nil && strings.HasPrefix(p, "/dev/dri/") && slices.Contains(nodes, filepath.Base(p)) {
			return fmt.Errorf("%s is using the graphics card", read("/proc", strings.Split(f, "/")[2], "comm"))
		}
	}
	return nil
}

func group(a string) string {
	p, _ := os.Readlink(filepath.Join(pciDir, a, "iommu_group"))
	return "/dev/vfio/" + filepath.Base(p)
}

// screen makes the text console release or reuse the graphics card.
func screen(on string) {
	l, _ := filepath.Glob("/sys/class/vtconsole/vtcon*")
	for _, c := range l {
		if strings.Contains(read(c, "name"), "frame buffer") {
			_ = os.WriteFile(c+"/bind", []byte(on), 0o200)
		}
	}
}

// move switches the driver; an empty to means give it back to the NAS.
func move(a, to string) error {
	if err := os.WriteFile(pciDir+a+"/driver_override", []byte(to+"\n"), 0o200); err != nil {
		return err
	}
	if driver(a) != "." {
		if err := os.WriteFile(pciDir+a+"/driver/unbind", []byte(a), 0o200); err != nil {
			return err
		}
	}
	err := os.WriteFile("/sys/bus/pci/drivers_probe", []byte(a), 0o200)
	if to != "" && driver(a) != to {
		return errors.Join(errors.New("Couldn't switch to "+to), err)
	}
	return nil
}

func (h Host) take(ctx context.Context, id string) error {
	g := Functions(id)
	a, _, _ := strings.Cut(strings.TrimPrefix(id, "pci:"), "/")
	if !idMatch.MatchString(id) || len(g) == 0 || !Same(id, pciID(a)) {
		return errors.New("Couldn't find the passed-through hardware. It may have been unplugged or moved to another slot. Remove it and add it again.")
	}
	if !passable(g) {
		return errors.New("This hardware can't be passed through")
	}
	if s := pciBusy(g); s != "" {
		return errors.New(s)
	}
	for _, x := range g {
		if driver(x) != vfio {
			if err := idle(pciDir + x); err != nil {
				return err
			}
		}
	}
	if b, err := exec.CommandContext(ctx, "modprobe", vfio).CombinedOutput(); err != nil {
		return errors.New("This system doesn't support hardware passthrough: " + strings.TrimSpace(string(b)))
	}
	for _, x := range g {
		if driver(x) == vfio {
			continue
		}
		if pciKind(x) == "gpu" {
			screen("0")
		}
		if err := move(x, vfio); err != nil {
			return errors.Join(errors.New("Couldn't switch the hardware"), err)
		}
	}
	_ = exec.CommandContext(ctx, "udevadm", "settle", "--timeout=5").Run()
	return os.Chown(group(g[0]), h.UID, h.GID)
}

// give returns the hardware to the NAS; not done while the VM is still running, otherwise it would wait until it shuts down.
func give(id string) error {
	gpu := false
	var mine []string
	for _, x := range Functions(id) {
		if driver(x) == vfio {
			mine = append(mine, x)
		}
	}
	if len(mine) == 0 {
		return nil
	}
	fd, err := unix.Open(group(mine[0]), unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("A VM is still using this hardware")
	}
	_ = unix.Close(fd)
	for _, x := range mine {
		err = errors.Join(err, move(x, ""))
		gpu = gpu || pciKind(x) == "gpu"
	}
	if gpu {
		screen("1")
	}
	return err
}

// FindUSB is the device's current position; 0 when not plugged in.
func FindUSB(id string) (bus, dev int) {
	for _, d := range usbPorts() {
		if usbID(d) == id {
			bus, _ = strconv.Atoi(read(usbDir, d, "busnum"))
			dev, _ = strconv.Atoi(read(usbDir, d, "devnum"))
			return bus, dev
		}
	}
	return 0, 0
}

func (h Host) usb(id string) error {
	for _, d := range usbPorts() {
		if usbID(d) != id {
			continue
		}
		if err := idle(usbDir + d); err != nil {
			return err
		}
		bus, dev := FindUSB(id)
		return os.Chown(fmt.Sprintf("/dev/bus/usb/%03d/%03d", bus, dev), h.UID, -1)
	}
	return errors.New("The device isn't plugged in")
}

// unlock lets this VM lock its own memory, needed for hardware passthrough; effective only for its process.
func (h Host) unlock(id string, pid, mb int) error {
	dir := "/proc/" + strconv.Itoa(pid)
	var st unix.Stat_t
	if err := unix.Stat(dir, &st); err != nil || pid <= 1 || int(st.Uid) != h.UID || !strings.HasSuffix(read(dir, "cgroup"), "/yesnas-vm-"+id+".service") {
		return errors.New("Invalid VM")
	}
	if mb <= 0 || mb > 1<<20 {
		return errors.New("Invalid memory size")
	}
	n := uint64(mb) << 20
	return unix.Prlimit(pid, unix.RLIMIT_MEMLOCK, &unix.Rlimit{Cur: n, Max: n}, nil)
}
