// Package gpu finds the graphics card and installs its compute driver, so the recognition service can use it.
// Installing runs in the root helper; the web side starts it and asks how far it is.
package gpu

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// PCI vendor IDs
const (
	NVIDIA = "0x10de"
	AMD    = "0x1002"
	Intel  = "0x8086"
)

// Vendors are the vendor IDs of this machine's graphics cards.
func Vendors() map[string]bool {
	out := map[string]bool{}
	devs, _ := filepath.Glob("/sys/bus/pci/devices/*")
	for _, d := range devs {
		class, _ := os.ReadFile(d + "/class")
		if !strings.HasPrefix(strings.TrimSpace(string(class)), "0x03") {
			continue
		}
		v, _ := os.ReadFile(d + "/vendor")
		out[strings.TrimSpace(string(v))] = true
	}
	return out
}

// Card is the card whose driver can be installed here: nvidia or intel; empty when there is none.
func Card() string {
	v := Vendors()
	switch {
	case v[NVIDIA]:
		return "nvidia"
	case v[Intel] && len(renderNodes()) > 0:
		return "intel"
	}
	return ""
}

// Size is about how much each driver downloads, MB.
var Size = map[string]int{"nvidia": 350, "intel": 70}

// Ready is whether the card's driver works for this process.
func Ready(card string) bool {
	switch card {
	case "nvidia":
		return exec.Command("nvidia-smi", "-L").Run() == nil
	case "intel":
		return exists("/etc/OpenCL/vendors/intel.icd") && RenderOK()
	}
	return false
}

// RenderOK is whether this process may use a render node of the graphics card.
func RenderOK() bool {
	return slices.ContainsFunc(renderNodes(), func(p string) bool { return unix.Access(p, unix.R_OK|unix.W_OK) == nil })
}

func renderNodes() []string {
	l, _ := filepath.Glob("/dev/dri/renderD*")
	return l
}

// Kept is whether installed software is still there after a restart: not so on a USB-stick system that runs only in memory.
func Kept() bool {
	b, err := os.ReadFile("/run/live/yesnas-storage-status")
	if err != nil {
		return true
	}
	return strings.HasPrefix(string(b), "active")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// Progress is how far installing is.
type Progress struct {
	Busy    bool   `json:"busy"`
	Pct     int    `json:"pct"`
	Step    string `json:"step"`
	Error   string `json:"error"`
	Done    bool   `json:"done"`    // a driver was installed since the helper started
	Restart bool   `json:"restart"` // installed, works after a restart
}

// Installer installs one driver at a time. UID is the account running YesNAS, which needs the card.
type Installer struct {
	UID int
	mu  sync.Mutex
	p   Progress
}

func (i *Installer) Progress() Progress {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.p
}

func (i *Installer) set(pct int, step string) {
	i.mu.Lock()
	i.p.Busy, i.p.Pct, i.p.Step = true, pct, step
	i.mu.Unlock()
}

// Start installs the driver for this machine's card in the background.
func (i *Installer) Start() error {
	card := Card()
	if card == "" {
		return errors.New("No graphics card that needs a driver was found")
	}
	if !Kept() {
		return errors.New("Save the system to a storage pool first, so the driver stays after a restart")
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.p.Busy {
		return errors.New("The driver is being installed")
	}
	i.p = Progress{Busy: true, Pct: 1, Step: "Preparing", Done: i.p.Done}
	go i.run(card)
	return nil
}

func (i *Installer) run(card string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	restart, err := i.install(ctx, card)
	slog.Info("gpu driver", "card", card, "restart", restart, "err", err)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.p = Progress{Done: i.p.Done || err == nil, Restart: err == nil && restart}
	if err != nil {
		i.p.Error = err.Error()
	}
}

func (i *Installer) install(ctx context.Context, card string) (restart bool, err error) {
	i.set(3, "Updating the software list")
	if out, err := apt(ctx, nil, "update"); err != nil {
		slog.Warn("apt update", "out", out)
		return false, errors.New("Couldn't reach the Ubuntu software sources. Check the network and try again")
	}
	var pkgs []string
	switch card {
	case "nvidia":
		i.set(10, "Finding the right driver")
		if pkgs, err = nvidiaPackages(ctx, func(pct int) { i.set(pct, "Finding the right driver") }); err != nil {
			return false, err
		}
	case "intel":
		pkgs = []string{"intel-opencl-icd"}
	}
	if err := i.aptInstall(ctx, 15, 95, pkgs...); err != nil {
		return false, err
	}
	i.set(96, "Setting up the graphics card")
	defer func() { _, _ = apt(ctx, nil, "clean") }()
	switch card {
	case "nvidia":
		for _, m := range []string{"nvidia", "nvidia_uvm"} {
			_ = exec.CommandContext(ctx, "modprobe", m).Run()
		}
		return !Ready("nvidia"), nil
	case "intel":
		return false, i.openRender(ctx)
	}
	return false, nil
}

// openRender lets the YesNAS account use the card: render nodes are meant for unprivileged compute.
// Joining the render group alone isn't enough, because running services keep their old groups until they restart.
func (i *Installer) openRender(ctx context.Context) error {
	rule := "SUBSYSTEM==\"drm\", KERNEL==\"renderD*\", MODE=\"0666\"\n"
	if err := os.WriteFile("/etc/udev/rules.d/70-yesnas-render.rules", []byte(rule), 0o644); err != nil {
		return err
	}
	_ = exec.CommandContext(ctx, "udevadm", "control", "--reload").Run()
	_ = exec.CommandContext(ctx, "udevadm", "trigger", "--subsystem-match=drm", "--action=change").Run()
	_ = exec.CommandContext(ctx, "udevadm", "settle", "--timeout=10").Run()
	if u, err := user.LookupId(strconv.Itoa(i.UID)); err == nil {
		_ = exec.CommandContext(ctx, "usermod", "-aG", "render,video", u.Username).Run()
	}
	return nil
}

var branchRe = regexp.MustCompile(`nvidia-driver-([0-9]+[a-z0-9-]*)`)

// nvidiaPackages picks the driver Ubuntu recommends for computing on this card, with kernel modules built for the running kernel.
func nvidiaPackages(ctx context.Context, step func(int)) ([]string, error) {
	if _, err := exec.LookPath("ubuntu-drivers"); err != nil {
		if out, err := apt(ctx, nil, "install", "-y", "--no-install-recommends", "ubuntu-drivers-common"); err != nil {
			slog.Warn("install ubuntu-drivers", "out", out)
			return nil, errors.New("Couldn't download the driver tool")
		}
	}
	step(12)
	out, err := exec.CommandContext(ctx, "ubuntu-drivers", "list", "--gpgpu").CombinedOutput()
	if err != nil {
		slog.Warn("ubuntu-drivers", "out", string(out))
	}
	var branches []string
	for _, m := range branchRe.FindAllStringSubmatch(string(out), -1) {
		branches = append(branches, strings.TrimSuffix(m[1], ","))
	}
	// newest first
	slices.SortFunc(branches, func(a, b string) int { return number(b) - number(a) })
	var u unix.Utsname
	_ = unix.Uname(&u)
	kernel := unix.ByteSliceToString(u.Release[:])
	for _, b := range branches {
		mods := fmt.Sprintf("linux-modules-nvidia-%s-%s", b, kernel)
		if !known(ctx, mods) {
			continue
		}
		return []string{mods, "nvidia-headless-no-dkms-" + b, "nvidia-utils-" + strings.TrimSuffix(b, "-open")}, nil
	}
	return nil, errors.New("Ubuntu has no driver for this NVIDIA card and the running system yet")
}

func number(branch string) int {
	n, _ := strconv.Atoi(strings.SplitN(branch, "-", 2)[0])
	return n
}

// known is whether the software sources have this package.
func known(ctx context.Context, pkg string) bool {
	out, err := exec.CommandContext(ctx, "apt-cache", "show", "--no-all-versions", pkg).Output()
	return err == nil && len(out) > 0
}

// aptInstall installs packages, reporting progress between from and to.
func (i *Installer) aptInstall(ctx context.Context, from, to int, pkgs ...string) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		// dlstatus is downloading, pmstatus installing; each goes from 0 to 100
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			f := strings.SplitN(sc.Text(), ":", 4)
			if len(f) < 3 {
				continue
			}
			pct, err := strconv.ParseFloat(f[2], 64)
			if err != nil {
				continue
			}
			mid := from + (to-from)*2/3
			switch f[0] {
			case "dlstatus":
				i.set(from+int(pct)*(mid-from)/100, "Downloading the driver")
			case "pmstatus":
				i.set(mid+int(pct)*(to-mid)/100, "Installing the driver")
			}
		}
	}()
	out, err := apt(ctx, w, append([]string{"install", "-y", "--no-install-recommends", "-o", "APT::Status-Fd=3"}, pkgs...)...)
	w.Close()
	<-done
	r.Close()
	if err != nil {
		slog.Warn("apt install", "pkgs", pkgs, "out", out)
		return fmt.Errorf("Couldn't install the driver: %s", last(out))
	}
	return nil
}

func apt(ctx context.Context, status *os.File, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "apt-get", args...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if status != nil {
		cmd.ExtraFiles = []*os.File{status} // becomes fd 3
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// last is the last meaningful line of the output.
func last(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for j := len(lines) - 1; j >= 0; j-- {
		if l := strings.TrimSpace(lines[j]); l != "" {
			return l
		}
	}
	return "unknown error"
}
