package vm

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func TestTTY(t *testing.T) {
	a, b := net.Pipe()
	x := &tty{conn: a, subs: map[chan []byte]bool{}}
	done := make(chan bool)
	go func() { x.pump(); done <- true }()
	say := func(s, want string) {
		t.Helper()
		_ = b.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := b.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		if want == "" {
			return
		}
		got := make([]byte, 100)
		if n, _ := b.Read(got); string(got[:n]) != want {
			t.Errorf("%q", got[:n])
		}
	}
	say("\x1b[=3h\x1b[2JGRUB", "")
	say("\x1b[1G\x1b[6n", "\x1b[1;1R")
	say("\x1b[32766;3", "")
	say("2766H\x1b[6n", "\x1b[36;120R")
	say("\x1b[6n\x1b[32766;32766H\x1b[6n", "\x1b[1;1R")
	if n, _ := b.Read(make([]byte, 20)); n != len("\x1b[36;120R") {
		t.Error("one answer")
	}
	if x.mu.Lock(); bytes.Contains(x.log, []byte("GRUB")) || !x.ready || x.size != ttySize {
		t.Errorf("%q", x.log)
	}
	x.mu.Unlock()
	for range 3000 {
		say("0123456789012345678901234567\r\n", "")
	}
	b.Close()
	<-done
	if len(x.log) > ttyKeep || len(x.log) < ttyKeep-100 || !bytes.HasPrefix(x.log, []byte("0123")) || x.subs != nil {
		t.Error(len(x.log))
	}
}
