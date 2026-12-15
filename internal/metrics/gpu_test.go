package metrics

import "testing"

// The average of a period is over the samples that could tell, and there is none when none could.
func TestBucketGPU(t *testing.T) {
	b := bucket{width: 60_000}
	busy := func(v float32) *float32 { return &v }
	b.add(Sample{T: 1_000, GPU: busy(10)})
	b.add(Sample{T: 2_000})
	b.add(Sample{T: 3_000, GPU: busy(30)})
	if s, ok := b.add(Sample{T: 61_000}); !ok || s.GPU == nil || *s.GPU != 20 {
		t.Fatalf("gpu = %v", s.GPU)
	}
	if s, ok := b.mean(); !ok || s.GPU != nil {
		t.Fatalf("gpu of a minute without it = %v", *s.GPU)
	}
}
