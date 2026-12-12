package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

const sseWriteTimeout = 10 * time.Second

// Ping is a heartbeat; the browser ignores it, but it detects dropped connections promptly.
var Ping = []byte(": ping\n\n")

// SSE is a Server-Sent Events connection.
type SSE struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func NewSSE(w http.ResponseWriter) *SSE {
	s := &SSE{w, http.NewResponseController(w)}
	_ = s.rc.SetReadDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	return s
}

// Send writes some frames and delivers them immediately.
func (s *SSE) Send(frames ...[]byte) error {
	_ = s.rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	for _, f := range frames {
		if _, err := s.w.Write(f); err != nil {
			return err
		}
	}
	return s.rc.Flush()
}

// Frame encodes an event, and it can be sent to multiple connections.
func Frame(event string, v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", event, data), nil
}
