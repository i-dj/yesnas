package vm

// Text console: Linux automatically opens a login prompt on the virtual serial port hvc0, which the web page shows in its own font, clearer than the screen.
//
// YesNAS stays connected to it, records recent output, and continues showing it when the web page is opened.

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"

	"github.com/coder/websocket"
	"yesnas/internal/events"
	"yesnas/internal/httpx"
)

const ttyKeep = 64 << 10

const (
	ttyOld  = `{"cols":80,"rows":24}` // systems that do not ask for the size
	ttyPast = `{"cols":100,"rows":30}`
	ttySize = `{"cols":120,"rows":36}`
)

type tty struct {
	mu    sync.Mutex
	conn  net.Conn
	log   []byte
	tail  []byte
	ready bool   // the system has taken over
	login bool   // a login prompt has appeared; the installer has none, and its screen is more useful
	size  string // the system lays out text for this size
	dirty bool
	subs  map[chan []byte]bool
}

// watchTTY connects to a running VM's text console and stores recent output; returns whether there was any output.
func (s *Service) watchTTY(id string) bool {
	s.ttyMu.Lock()
	defer s.ttyMu.Unlock()
	t := s.ttys[id]
	if t == nil {
		c, err := net.Dial("unix", s.run(id, "tty"))
		if err != nil {
			return false
		}
		t = &tty{conn: c, subs: map[chan []byte]bool{}}
		t.log, _ = os.ReadFile(s.run(id, "tty.log"))
		t.login = len(t.log) > 0
		t.ready = t.login
		size, err := os.ReadFile(s.run(id, "tty.wide"))
		t.size = cmp.Or(string(size), ttyPast) // older versions stored an empty file
		if err != nil {
			t.size = ttyOld
		}
		s.ttys[id] = t
		go func() {
			t.pump()
			s.ttyMu.Lock()
			delete(s.ttys, id)
			s.ttyMu.Unlock()
		}()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.dirty && t.login {
		t.dirty = os.WriteFile(s.run(id, "tty.log"), t.log, 0o600) != nil
		_ = os.WriteFile(s.run(id, "tty.wide"), []byte(t.size), 0o600)
	}
	return t.login
}

func (t *tty) pump() {
	defer t.conn.Close()
	buf := make([]byte, 32<<10)
	for {
		n, err := t.conn.Read(buf)
		if n > 0 {
			t.got(bytes.Clone(buf[:n]))
		}
		if err != nil {
			break
		}
	}
	t.mu.Lock()
	for c := range t.subs {
		close(c)
	}
	t.subs = nil
	t.mu.Unlock()
}

var (
	firmware = []byte("\x1b[=3h")                 // the motherboard's screen clear at boot
	askName  = []byte("\x1bP+q6E616D65\x1b\\")    // terminal type
	askEnd   = []byte("\x1b[32766;32766H\x1b[6n") // terminal size
	askAt    = []byte("\x1b[6n")
	prompt   = []byte("login: ")
)

// got records output and distributes it to open web pages. Output from the motherboard and boot menu is dropped: they lay out for another size, and answering them would also interrupt booting.
func (t *tty) got(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tail := t.tail
	win := append(bytes.Clone(tail), b...)
	t.tail = win[max(0, len(win)-32):]
	seen := func(m []byte) bool { // may arrive in two parts
		i := bytes.LastIndex(win, m)
		return i >= 0 && i+len(m) > len(tail)
	}
	if seen(firmware) {
		t.ready, t.login, t.log = false, false, nil
		if len(t.subs) == 0 {
			t.size = ttyOld
		}
	}
	if !t.ready {
		if !seen(askName) && !seen(askAt) && !seen(prompt) {
			return
		}
		t.ready = true
		b = append([]byte("\x1bc"), b[max(0, bytes.LastIndexByte(b[:max(0, len(b)-len(prompt))], '\n')):]...)
	}
	t.login = t.login || seen(prompt)
	// the system asks for the terminal's type and size. The web page does not answer the type; the size is answered on its behalf when no web page is open
	if seen(askName) {
		_, _ = t.conn.Write([]byte("\x1bP1+r6E616D65=787465726D2D323536636F6C6F72\x1b\\")) // xterm-256color
	}
	if len(t.subs) == 0 {
		if seen(askEnd) {
			t.size = ttySize
		}
		// it asks twice at once: the current position, and the position after moving to the bottom right corner
		for i := max(0, len(tail)-len(askAt)+1); ; i += len(askAt) {
			n := bytes.Index(win[i:], askAt)
			if n < 0 {
				break
			}
			i += n
			at := "\x1b[1;1R"
			if bytes.HasSuffix(win[:i+len(askAt)], askEnd) {
				at = "\x1b[36;120R"
			}
			_, _ = t.conn.Write([]byte(at))
		}
	}
	t.log = append(t.log, b...)
	if n := len(t.log) - ttyKeep; n > 0 { // start from a whole line, so control sequences are not cut
		if i := bytes.IndexByte(t.log[n:], '\n'); i >= 0 {
			n += i + 1
		}
		t.log = bytes.Clone(t.log[n:])
	}
	t.dirty = true
	for c := range t.subs {
		select {
		case c <- b:
		default: // the web page is too slow to receive; make it reconnect
			close(c)
			delete(t.subs, c)
		}
	}
}

// terminal connects the web page to the text console; it sends the terminal size first, then the earlier output.
func (s *Service) terminal(w http.ResponseWriter, r *http.Request) {
	v, _, err := s.find(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.watchTTY(v.ID)
	s.ttyMu.Lock()
	t := s.ttys[v.ID]
	s.ttyMu.Unlock()
	if t == nil {
		httpx.Fail(w, http.StatusConflict, errOff.Error())
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	out := make(chan []byte, 256)
	t.mu.Lock()
	if t.subs == nil {
		t.mu.Unlock()
		return
	}
	past, size := bytes.Clone(t.log), t.size
	t.subs[out] = true
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.subs, out)
		t.mu.Unlock()
	}()
	s.rec.Record(events.Info, source, fmt.Sprintf("Opened the console of %s", v.Name))
	go func() {
		defer cancel()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if _, err := t.conn.Write(b); err != nil {
				return
			}
		}
	}()
	if ws.Write(ctx, websocket.MessageText, []byte(size)) != nil || ws.Write(ctx, websocket.MessageBinary, past) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case b, ok := <-out:
			if !ok || ws.Write(ctx, websocket.MessageBinary, b) != nil {
				return
			}
		}
	}
}
