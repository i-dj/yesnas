package vm

import (
	"bytes"
	"strings"
	"testing"
)

type link struct {
	*strings.Reader
	bytes.Buffer
}

func (l *link) Read(b []byte) (int, error)  { return l.Reader.Read(b) }
func (l *link) Write(b []byte) (int, error) { return l.Buffer.Write(b) }

func TestNumLock(t *testing.T) {
	hello := "RFB 003.008\n\x01\x01\x00\x00\x00\x00" + strings.Repeat("\x00", 20) + "\x00\x00\x00\x02vm"
	for led, want := range map[string]bool{"\x00": false, "\x02": true, "\x05": false, "\x07": true} {
		l := &link{Reader: strings.NewReader(hello + "\x00\x00\x00\x01" + strings.Repeat("\x00", 8) + "\xff\xff\xfe\xfb" + led)}
		if got, err := readNumLock(l); err != nil || got != want {
			t.Error(got, err)
		}
	}
	if _, err := readNumLock(&link{Reader: strings.NewReader(hello)}); err == nil {
		t.Error("want error")
	}
}
