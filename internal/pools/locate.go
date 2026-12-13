package pools

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// locateFor is how long a drive's light blinks after Locate.
const locateFor = 30 * time.Second

var (
	locating   = map[string]context.CancelFunc{} // drive → stops its blinking
	locatingMu sync.Mutex
)

// locate makes a drive's light blink so it can be found in the case: the bay's locate light when the backplane has one (ledctl),
// otherwise its activity light, by reading from it in a rhythm of its own (see rhythm). Reading only, so data is never touched. Pressing again starts the 30 seconds over.
func locate(tree []block, name string) error {
	var d *block
	for i := range tree {
		if tree[i].Kname == name && tree[i].Type == "disk" {
			d = &tree[i]
		}
	}
	if d == nil {
		return errors.New("Drive not found")
	}
	dev := "/dev/" + name
	ctx, stop := context.WithTimeout(context.Background(), locateFor)
	locatingMu.Lock()
	if old := locating[name]; old != nil {
		old()
	}
	locating[name] = stop
	locatingMu.Unlock()
	done := func() {
		stop()
		locatingMu.Lock()
		defer locatingMu.Unlock()
		// a newer press has its own stop; leave it
		if locating[name] != nil && ctx.Err() != nil {
			delete(locating, name)
		}
	}
	if path, err := exec.LookPath("ledctl"); err == nil && exec.Command(path, "locate="+dev).Run() == nil {
		go func() {
			defer done()
			<-ctx.Done()
			_ = exec.Command(path, "locate_off="+dev).Run()
		}()
		return nil
	}
	f, err := os.OpenFile(dev, os.O_RDONLY|syscall.O_DIRECT, 0)
	if err != nil {
		stop()
		return errors.New("Couldn't read the drive")
	}
	size, _ := f.Seek(0, 2)
	go func() {
		defer done()
		defer f.Close()
		blink(ctx, f, size)
	}()
	return nil
}

// rhythm is the locate pattern, unlike ordinary reading and writing: two short flashes, then a long pause, over and over.
// Each pair is how long the light is on (reading), then off (resting).
var rhythm = [][2]time.Duration{{150 * time.Millisecond, 150 * time.Millisecond}, {150 * time.Millisecond, 900 * time.Millisecond}}

// blink reads small blocks at random places while the light should be on, and rests while it should be off, following rhythm.
func blink(ctx context.Context, f *os.File, size int64) {
	const chunk = 256 << 10
	// O_DIRECT needs an aligned buffer: memory from mmap starts on a page
	buf, err := syscall.Mmap(-1, 0, chunk, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return
	}
	defer syscall.Munmap(buf)
	blocks := size / chunk
	for ctx.Err() == nil {
		for _, step := range rhythm {
			on := time.Now().Add(step[0])
			for time.Now().Before(on) && ctx.Err() == nil {
				at := int64(0)
				if blocks > 1 {
					at = rand.Int64N(blocks) * chunk
				}
				if _, err := f.ReadAt(buf, at); err != nil {
					return
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(step[1]):
			}
		}
	}
}
