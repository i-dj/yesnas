package vm

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"
)

// numLock reads the keyboard LEDs from VNC to see whether Num Lock is on; QEMU's management interface does not have it.
func (s *Service) numLock(ctx context.Context, id string) (bool, error) {
	c, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", s.run(id, "vnc"))
	if err != nil {
		return false, errOff
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return readNumLock(c)
}

func readNumLock(c io.ReadWriter) (bool, error) {
	bad := errors.New("Couldn't read the keyboard state")
	var fail error
	read := func(n int) []byte {
		b := make([]byte, n)
		if fail == nil {
			_, fail = io.ReadFull(c, b)
		}
		return b
	}
	send := func(b ...byte) {
		if fail == nil {
			_, fail = c.Write(b)
		}
	}
	send(read(12)...)     // version
	read(int(read(1)[0])) // authentication method
	send(1)               // no password
	ok := read(4)         // result
	send(1)               // do not disconnect others
	hello := read(2 + 2 + 16 + 4)
	if fail != nil || binary.BigEndian.Uint32(ok) != 0 {
		return false, errors.Join(bad, fail)
	}
	size := binary.BigEndian.Uint32(hello[20:])
	if size > 1024 {
		return false, bad
	}
	read(int(size))
	send(2, 0, 0, 1, 0xff, 0xff, 0xfe, 0xfb) // only the keyboard LEDs: encoding -261
	b := read(4 + 12 + 1)
	if fail != nil || b[0] != 0 || int32(binary.BigEndian.Uint32(b[12:])) != -261 {
		return false, errors.Join(bad, fail)
	}
	return b[16]&2 != 0, nil
}
