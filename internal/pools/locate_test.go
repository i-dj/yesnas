package pools

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// blink reads for as long as it is asked to and then stops on its own.
func TestBlink(t *testing.T) {
	p := filepath.Join(t.TempDir(), "disk")
	if err := os.WriteFile(p, make([]byte, 4<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ctx, stop := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer stop()
	start := time.Now()
	blink(ctx, f, 4<<20)
	if d := time.Since(start); d < 500*time.Millisecond || d > 2*time.Second {
		t.Fatalf("blinked for %v", d)
	}
}

func TestLocateUnknownDrive(t *testing.T) {
	if err := locate([]block{{Kname: "sda", Type: "disk"}}, "sdz"); err == nil {
		t.Fatal("want an error for a missing drive")
	}
}
