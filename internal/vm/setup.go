package vm

// Installs the shared folder tools inside Windows for the user: after reaching the desktop, open "Run" and type the script on the disc.
// It types only when the "Run" window is actually seen to pop up, so it never types blindly on the lock screen, the login screen or during installation.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"time"

	"yesnas/internal/events"
)

// the disc's drive letter is not fixed, so try each; too long and the typing takes a long time.
const setupLine = `cmd /cfor %i in (d e f g h i)do %i:yesnas.vbs /q`

const mostTries = 12 // per boot

var errDesk = errors.New("Sign in to the Windows desktop, then try again.")

type watch struct {
	since int64
	tries int
	last  image.Image // the screen seen last time
	tried image.Image // the screen when it did not succeed; try again only after it changes
	still int
}

func (s *Service) installer(ctx context.Context) {
	seen := map[string]*watch{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		s.mu.Lock()
		var list []VM
		for _, v := range s.list {
			n := s.at(v.ID)
			if v.Kind != "windows" || v.Tools || len(v.Folders) == 0 || n.State != "running" || n.Since == 0 || time.Since(time.UnixMilli(n.Since)) < 20*time.Second {
				continue
			}
			if w := seen[v.ID]; w == nil || w.since != n.Since {
				seen[v.ID] = &watch{since: n.Since}
			}
			if seen[v.ID].tries < mostTries {
				list = append(list, v)
			}
		}
		s.mu.Unlock()
		for _, v := range list {
			if v.fromCD() {
				continue
			}
			w := seen[v.ID]
			now, err := s.shot(ctx, v.ID)
			if err != nil {
				continue
			}
			if w.last != nil && differ(w.last, now) < .005 { // the clock and cursor move
				w.still++
			} else {
				w.still = 0
			}
			w.last = now
			if w.still < 2 || w.tried != nil && differ(w.tried, now) < .1 {
				continue
			}
			w.tries++
			w.tried, w.still = now, 0
			if err := s.putTools(ctx, v); err != nil && !errors.Is(err, errDesk) {
				slog.Warn("vm tools", "vm", v.ID, "err", err)
			}
		}
	}
}

// putTools installs the tools; returns errDesk when not on the desktop.
func (s *Service) putTools(ctx context.Context, v VM) error {
	s.typing.Lock()
	defer s.typing.Unlock()
	before, err := s.shot(ctx, v.ID)
	if err != nil {
		return err
	}
	if err := s.keys(ctx, v.ID, "meta_l", "r"); err != nil {
		return err
	}
	open := false
	for range 4 { // it appears slowly right after boot
		time.Sleep(700 * time.Millisecond)
		after, err := s.shot(ctx, v.ID)
		if err != nil {
			return err
		}
		if open = runBox(before, after); open {
			break
		}
		if differ(before, after) > .2 { // the lock screen was dismissed
			_ = s.keys(ctx, v.ID, "esc")
			return errDesk
		}
	}
	if !open {
		return errDesk
	}
	// type with Alt plus number keys, unaffected by a Chinese input method being on; if Num Lock is off, turn it on first and restore it afterwards
	num, err := s.numLock(ctx, v.ID)
	if err != nil {
		_ = s.keys(ctx, v.ID, "esc")
		return err
	}
	if !num {
		if err := s.keys(ctx, v.ID, "num_lock"); err != nil {
			return err
		}
		defer func() { _ = s.keys(ctx, v.ID, "num_lock") }()
		time.Sleep(300 * time.Millisecond)
	}
	for _, c := range setupLine {
		if err := s.alt(ctx, v.ID, int(c)); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	from, err := s.toolsRead(ctx, v.ID)
	if err != nil {
		return err
	}
	if err := s.keys(ctx, v.ID, "ret"); err != nil {
		return err
	}
	for range 20 { // reading the script means it ran
		time.Sleep(500 * time.Millisecond)
		if n, err := s.toolsRead(ctx, v.ID); err == nil && n-from >= int64(len(script)) {
			s.rec.Record(events.OK, source, v.Name+": installed the shared folder tools")
			return s.edit(v.ID, func(x *VM) { x.Tools, x.ToolsV = true, toolsNow })
		}
	}
	_ = s.keys(ctx, v.ID, "esc")
	return errors.New("Couldn't install. Try again.")
}

func (s *Service) shot(ctx context.Context, id string) (image.Image, error) {
	to := s.run(id, "screen-"+newID())
	defer os.Remove(to)
	if err := qmp(ctx, s.run(id, "qmp"), func(do func(string, any, any) error) error {
		return do("screendump", map[string]any{"filename": to, "format": "png"}, nil)
	}); err != nil {
		return nil, err
	}
	f, err := os.Open(to)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

func (s *Service) toolsRead(ctx context.Context, id string) (n int64, err error) {
	err = qmp(ctx, s.run(id, "qmp"), func(do func(string, any, any) error) error {
		var l blocks
		if err := do("query-blockstats", nil, &l); err != nil {
			return err
		}
		for _, b := range l {
			if b.Qdev == "tools" {
				n = b.Stats.Read
				return nil
			}
		}
		return errors.New("Restart the VM to install")
	})
	return n, err
}

func (s *Service) keys(ctx context.Context, id string, names ...string) error {
	var l []any
	for _, k := range names {
		l = append(l, map[string]any{"type": "qcode", "data": k})
	}
	return qmp(ctx, s.run(id, "qmp"), func(do func(string, any, any) error) error {
		return do("send-key", map[string]any{"keys": l}, nil)
	})
}

// alt holds Alt and types the character's code on the numeric keypad. Each character connects separately, so it does not hold the connection all the time.
func (s *Service) alt(ctx context.Context, id string, code int) error {
	var l []any
	key := func(k string, down bool) {
		l = append(l, map[string]any{"type": "key", "data": map[string]any{"down": down, "key": map[string]any{"type": "qcode", "data": k}}})
	}
	key("alt", true)
	for _, d := range fmt.Sprint(code) {
		key("kp_"+string(d), true)
		key("kp_"+string(d), false)
	}
	key("alt", false)
	return qmp(ctx, s.run(id, "qmp"), func(do func(string, any, any) error) error {
		return do("input-send-event", map[string]any{"events": l}, nil)
	})
}

func changed(a, b image.Image, x, y int) bool {
	r, g, u, _ := a.At(x, y).RGBA()
	r2, g2, u2, _ := b.At(x, y).RGBA()
	const d = 12 << 8
	far := func(a, b uint32) bool { return a > b+d || b > a+d }
	return far(r, r2) || far(g, g2) || far(u, u2)
}

// differ is the fraction of the whole screen that changed.
func differ(a, b image.Image) float64 {
	if a.Bounds() != b.Bounds() {
		return 1
	}
	n, size := 0, a.Bounds().Size()
	for y := 0; y < size.Y; y += 2 {
		for x := 0; x < size.X; x += 2 {
			if changed(a, b, x, y) {
				n++
			}
		}
	}
	return float64(n*4) / float64(max(1, size.X*size.Y))
}

// runBox judges whether "Run" popped up: it is always at the bottom left, above the taskbar, and elsewhere barely changes.
func runBox(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	in, out, size := 0, 0, a.Bounds().Size()
	for y := 0; y < size.Y-30; y += 2 {
		for x := 0; x < size.X; x += 2 {
			switch {
			case !changed(a, b, x, y):
			case x < min(660, size.X*2/3) && y > size.Y-400:
				in++
			case y < size.Y-72: // an extra icon appears on the taskbar
				out++
			}
		}
	}
	return in*4 > 30000 && out*4 < size.X*size.Y*4/100
}
