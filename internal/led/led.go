// Package led keeps the power light of the UGREEN DXP480T steadily on.
// This light is controlled by a separate chip, which keeps blinking after power-on until the system tells it that it has started.
package led

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	addr        = 0x26
	regSet      = 0xa0 // turn on
	regClear    = 0xb1 // turn off
	modeWhite   = 0x50 // 0 steady, 1 blinking, 2 breathing
	modeOrange  = 0x51
	white       = 1
	orange      = 2
	ioctlSlave  = 0x0703
	ioctlSMBus  = 0x0720
	smbusWrite  = 0
	smbusRead   = 1
	smbusByte   = 2
	settle      = 15 * time.Millisecond // the chip needs a rest after a write
	productFile = "/sys/class/dmi/id/product_name"
)

type bus interface {
	read(reg byte) (byte, error)
	write(reg, v byte) error
}

// Steady acts only after recognizing this machine; on other machines it does nothing.
func Steady() {
	name, _ := os.ReadFile(productFile)
	if !supported(string(name)) {
		return
	}
	var err error
	for i := range 5 {
		if i > 0 {
			time.Sleep(2 * time.Second)
		}
		if err = apply(); err == nil {
			slog.Info("power led steady")
			return
		}
	}
	slog.Warn("power led", "err", err)
}

func supported(product string) bool { return strings.HasPrefix(strings.TrimSpace(product), "DXP480T") }

func apply() error {
	dev, err := find("/sys/bus/i2c/devices")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), ioctlSlave, addr); e != 0 {
		return e
	}
	return steady(smbus{f})
}

// find looks up the bus by name; the number may differ on each boot.
func find(root string) (string, error) {
	names, _ := filepath.Glob(filepath.Join(root, "i2c-*", "name"))
	for _, n := range names {
		if b, _ := os.ReadFile(n); strings.HasPrefix(string(b), "SMBus I801") {
			return "/dev/" + filepath.Base(filepath.Dir(n)), nil
		}
	}
	return "", errors.New("no SMBus I801 adapter")
}

func steady(b bus) error {
	for _, id := range [][2]byte{{0x5a, 0xa5}, {0x5b, 0xb5}} {
		v, err := b.read(id[0])
		if err != nil {
			return err
		}
		if v != id[1] {
			return errors.New("not the led controller")
		}
	}
	for _, w := range [][2]byte{{modeOrange, 0}, {regClear, orange}, {modeWhite, 0}, {regSet, white}} {
		if err := b.write(w[0], w[1]); err != nil {
			return err
		}
		time.Sleep(settle)
	}
	for _, reg := range []byte{modeWhite, modeOrange} {
		if v, err := b.read(reg); err != nil {
			return err
		} else if v != 0 {
			return errors.New("led still blinking")
		}
	}
	return nil
}

type smbus struct{ f *os.File }

type request struct {
	rw, command byte
	size        uint32
	data        *[34]byte
}

func (s smbus) do(rw, reg byte, data *[34]byte) error {
	r := request{rw: rw, command: reg, size: smbusByte, data: data}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, s.f.Fd(), ioctlSMBus, uintptr(unsafe.Pointer(&r))); e != 0 {
		return e
	}
	return nil
}

func (s smbus) read(reg byte) (byte, error) {
	var d [34]byte
	err := s.do(smbusRead, reg, &d)
	return d[0], err
}

func (s smbus) write(reg, v byte) error { return s.do(smbusWrite, reg, &[34]byte{v}) }
