package files

import (
	"testing"
	"time"
)

// A file the browser gave up on must not keep the batch waiting for it.
func TestSkippedFileEndsBatch(t *testing.T) {
	b := &batch{Files: []*piece{{Name: "a", Size: 10, Done: true}, {Name: "b", Size: 90, Skip: true}}}
	b.Files[0].got.Store(10)
	if n := b.left(); n != 0 {
		t.Fatalf("left %d", n)
	}
	if p := b.progress(time.Now(), time.Second); p.Pct != 100 {
		t.Fatalf("pct %v", p.Pct)
	}
}
