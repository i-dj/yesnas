package vm

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestDisc(t *testing.T) {
	b := disc("YESNAS", []discFile{{"A.TXT", []byte("hello")}, {"B.TXT", bytes.Repeat([]byte("x"), 3000)}})
	if len(b) != 24*2048 || string(b[16*2048+40:16*2048+46]) != "YESNAS" || binary.LittleEndian.Uint32(b[16*2048+80:]) != 24 {
		t.Fatal("wrong volume info", len(b))
	}
	if string(b[21*2048:21*2048+5]) != "hello" || b[22*2048] != 'x' {
		t.Fatal("wrong file position")
	}
}
