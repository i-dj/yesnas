package vm

// A Windows install disc must have a key pressed within a few seconds to boot, or it stops at the boot menu. When the system drive is still empty, or disc-first is set, press it for the user.

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const blank = 64 << 20 // if the system drive uses less than this, no system is installed yet

// empty means no system is installed on the system drive yet.
func (v VM) empty() bool {
	i, err := os.Stat(v.disk())
	return err == nil && i.Sys().(*syscall.Stat_t).Blocks*512 < blank
}

// fromCD means this time it must boot from the disc.
func (v VM) fromCD() bool {
	return v.Kind == "windows" && v.ISO != "" && (v.CDFirst || v.empty())
}

// press presses space when reading starts from the disc, and stops once the installer is read, so it does not hit buttons inside.
// It reconnects every time: QEMU accepts only one at a time, and holding on would block other operations.
func (s *Service) press(v VM) {
	if !v.fromCD() {
		return
	}
	first, done := int64(-1), false
	for end := time.Now().Add(30 * time.Second); !done && time.Now().Before(end) && s.ctx.Err() == nil; time.Sleep(500 * time.Millisecond) {
		err := qmp(s.ctx, s.run(v.ID, "qmp"), func(do func(string, any, any) error) error {
			var l blocks
			if err := do("query-blockstats", nil, &l); err != nil {
				return err
			}
			for _, b := range l {
				if b.Qdev != "cd0" {
					continue
				}
				if first < 0 {
					first = b.Stats.Read
				}
				n := b.Stats.Read - first
				if done = n > 8<<20; n > 1<<20 && !done {
					return do("send-key", map[string]any{"keys": []any{map[string]any{"type": "qcode", "data": "spc"}}}, nil)
				}
			}
			return nil
		})
		if errors.Is(err, errOff) {
			return
		}
	}
}
