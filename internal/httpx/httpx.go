// Package httpx is the HTTP toolkit shared by modules.
package httpx

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"yesnas/internal/i18n"
)

// NewServer sets no WriteTimeout: the event stream is a long connection, and it controls the deadline of each write itself.
// When ctx ends, the contexts of all requests end together, so long connections do not hold up shutdown.
func NewServer(ctx context.Context, addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           slowLog(h),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}

// Slow is how long an API reply must take to be recorded: when the drive is busy, the log shows which APIs were slowed.
const Slow = 800 * time.Millisecond

// slowLog records slow API replies. Long connections such as the event stream and terminal never end by nature, so they do not count.
func slowLog(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		if d := time.Since(start); d > Slow && strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("Upgrade") == "" && !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			slog.Info("slow API reply", "method", r.Method, "path", r.URL.Path, "ms", d.Milliseconds())
		}
	})
}

func JSON(w http.ResponseWriter, v any) { write(w, http.StatusOK, v) }

// Accepted replies that the work goes on in the background.
func Accepted(w http.ResponseWriter, v any) { write(w, http.StatusAccepted, v) }

// Big is like JSON, for lists that may be very long: compressed when the browser supports it, so it is fast over the internet too.
func Big(w http.ResponseWriter, r *http.Request, v any) {
	if !acceptsGzip(r) {
		JSON(w, v)
		return
	}
	body, ok := encode(w, v)
	if !ok {
		return
	}
	w.Header().Set("Vary", "Accept-Encoding")
	w.Header().Set("Content-Encoding", "gzip")
	zw, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	_, _ = zw.Write(body)
	_ = zw.Close()
}

func acceptsGzip(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

// Fail replies with an error; msg is translated by the request's language (see i18n.Header).
func Fail(w http.ResponseWriter, status int, msg string) {
	write(w, status, map[string]string{"error": i18n.T(i18n.Of(w), msg)})
}

func write(w http.ResponseWriter, status int, v any) {
	if body, ok := encode(w, v); ok {
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

// encode converts to JSON and writes the response header; on failure it has already replied with an error.
func encode(w http.ResponseWriter, v any) ([]byte, bool) {
	body, err := json.Marshal(v)
	if err != nil {
		slog.Error("encode response", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	return body, true
}
