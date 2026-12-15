// Package metrics samples CPU, memory, network, disk and temperature once a second, and keeps history curves.
package metrics

import "math"

// Sample is the resource usage at one moment (or averaged over a period).
type Sample struct {
	T     int64   `json:"t"`     // Unix milliseconds
	CPU   float32 `json:"cpu"`   // %
	Mem   float32 `json:"mem"`   // used GiB
	Down  float32 `json:"down"`  // Mbps
	Up    float32 `json:"up"`    // Mbps
	Read  float32 `json:"read"`  // MB/s
	Write float32 `json:"write"` // MB/s
	Temp  float32 `json:"temp"`  // °C, 0 means no sensor

	// GPU is how busy the graphics processor is (%), nil when it can't be told
	GPU *float32 `json:"gpu,omitempty"`

	// IO is each drive's read/write (MB/s) in this second, and the indicator on the drives page blinks by it; only in live data, not in history
	IO map[string]float32 `json:"io,omitempty"`
}

// values lets summing and averaging avoid repeating each field.
func (s *Sample) values() [7]*float32 {
	return [...]*float32{&s.CPU, &s.Mem, &s.Down, &s.Up, &s.Read, &s.Write, &s.Temp}
}

func round(v float64, digits int) float32 {
	p := math.Pow10(digits)
	return float32(math.Round(v*p) / p)
}

// bucket merges the samples falling in the same time period into one average.
type bucket struct {
	width int64 // milliseconds
	start int64
	sum   [7]float64
	n     int

	// not every sample can tell how busy the graphics processor is, so it is counted by itself
	gpu  float64
	gpuN int
}

// add adds a sample; when entering the next period, it returns the previous period's average.
func (b *bucket) add(s Sample) (done Sample, ok bool) {
	if start := s.T - s.T%b.width; start != b.start {
		done, ok = b.mean()
		*b = bucket{width: b.width, start: start}
	}
	for i, v := range s.values() {
		b.sum[i] += float64(*v)
	}
	b.n++
	if s.GPU != nil {
		b.gpu += float64(*s.GPU)
		b.gpuN++
	}
	return done, ok
}

func (b *bucket) mean() (Sample, bool) {
	if b.n == 0 {
		return Sample{}, false
	}
	s := Sample{T: b.start}
	for i, v := range s.values() {
		*v = round(b.sum[i]/float64(b.n), 2)
	}
	if b.gpuN > 0 {
		busy := round(b.gpu/float64(b.gpuN), 2)
		s.GPU = &busy
	}
	return s, true
}
