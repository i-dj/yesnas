package pools

import (
	"os"
	"syscall"
	ptr "unsafe"
)

// noCow turns off btrfs checksums for this empty file: they make writes go through the cache, so what is measured is the processor rather than the drive. Other file systems ignore it.
func noCow(f *os.File) {
	const get, set, flag = 0x80086601, 0x40086602, 0x00800000
	var v int
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), get, uintptr(ptr.Pointer(&v))); e == 0 {
		v |= flag
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), set, uintptr(ptr.Pointer(&v)))
	}
}
