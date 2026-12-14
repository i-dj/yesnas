// Package stream pushes each module's latest state to the browser in real time (Server-Sent Events).
package stream

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

const heartbeat = 20 * time.Second

// Localizer is a message with text to translate per language: when Publish receives one, it encodes another copy for connections that want Chinese.
type Localizer interface{ Localize(lang string) any }

// Hub remembers the latest message for each topic: a new connection first receives the whole current state, then only changes.
// A message is encoded only once and all connections share the same bytes; the Chinese version of a Localizer is encoded once, only when someone wants Chinese.
type Hub struct {
	mu     sync.RWMutex
	last   map[string][]byte
	lastZh map[string][]byte    // Chinese version; absent if not yet encoded
	source map[string]Localizer // original messages of topics to translate, used to encode for new Chinese connections
	subs   map[*sub]struct{}
	zh     int // number of connections that want Chinese
	// Topics returns which topics this connection may receive; when unset, all are received
	Topics func(r *http.Request) func(topic string) bool
	// Local gives the translation method per topic, for publishing modules that do not implement Localizer themselves; set before Run
	Local map[string]func(v any, lang string) any
}

// localFunc binds a translation method from Local to a message
type localFunc struct {
	v any
	f func(v any, lang string) any
}

func (l localFunc) Localize(lang string) any { return l.f(l.v, lang) }

// sub is one connection. Each topic carries its whole latest state, so only the newest unsent message per topic is kept:
// a connection that falls behind skips to the latest instead of being cut off, and its memory stays bounded by the number of topics.
type sub struct {
	lang string
	ok   func(topic string) bool // topics this connection may receive
	wake chan struct{}           // signals that pending has something

	mu      sync.Mutex
	pending map[string][]byte
	order   []string // topics in pending, in the order they arrived
}

func (c *sub) put(topic string, frame []byte) {
	c.mu.Lock()
	if _, ok := c.pending[topic]; !ok {
		c.order = append(c.order, topic)
	}
	c.pending[topic] = frame
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// take returns the waiting messages, renamed for the browser, and empties the queue.
func (c *sub) take() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([][]byte, 0, len(c.order))
	for _, t := range c.order {
		out = append(out, rename(t, c.pending[t]))
	}
	c.order, c.pending = c.order[:0], map[string][]byte{}
	return out
}

func NewHub() *Hub {
	return &Hub{last: map[string][]byte{}, lastZh: map[string][]byte{}, source: map[string]Localizer{}, subs: map[*sub]struct{}{}}
}

// Publish never blocks, and only queues a message for connections allowed to receive its topic.
func (h *Hub) Publish(topic string, v any) {
	frame, err := httpx.Frame(topic, v)
	if err != nil {
		slog.Error("encode message", "topic", topic, "err", err)
		return
	}
	l, local := v.(Localizer)
	if f := h.Local[strings.SplitN(topic, "@", 2)[0]]; !local && f != nil {
		l, local = localFunc{v, f}, true
	}
	var zh []byte
	if local {
		h.mu.RLock()
		want := h.zh > 0
		h.mu.RUnlock()
		if want {
			zh = encode(topic, l)
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	h.last[topic] = frame
	delete(h.lastZh, topic)
	delete(h.source, topic)
	if local {
		h.source[topic] = l
		if zh == nil && h.zh > 0 { // someone just wanted Chinese
			zh = encode(topic, l)
		}
		if zh != nil {
			h.lastZh[topic] = zh
		}
	}
	for c := range h.subs {
		if !c.ok(topic) {
			continue
		}
		f := frame
		if c.lang == i18n.Zh && zh != nil {
			f = zh
		}
		c.put(topic, f)
	}
}

// encode encodes the Chinese version; when it cannot, the English one is used
func encode(topic string, l Localizer) []byte {
	f, err := httpx.Frame(topic, l.Localize(i18n.Zh))
	if err != nil {
		slog.Error("encode message", "topic", topic, "err", err)
		return nil
	}
	return f
}

// drop removes a connection; the lock must be held first
func (h *Hub) drop(c *sub) {
	if _, ok := h.subs[c]; ok {
		delete(h.subs, c)
		if c.lang == i18n.Zh {
			h.zh--
		}
	}
}

// Watched says whether anyone is watching now; when nobody is, modules can skip collection done only for display.
func (h *Hub) Watched() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs) > 0
}

func (h *Hub) subscribe(ok func(string) bool) (c *sub, current [][]byte) {
	return h.subscribeIn(ok, i18n.En)
}

// subscribeIn is the same as subscribe; lang is the language this connection wants
func (h *Hub) subscribeIn(ok func(string) bool, lang string) (c *sub, current [][]byte) {
	c = &sub{lang: lang, ok: ok, wake: make(chan struct{}, 1), pending: map[string][]byte{}}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[c] = struct{}{}
	if lang == i18n.Zh {
		h.zh++
	}
	for t, f := range h.last {
		if !ok(t) {
			continue
		}
		if l := h.source[t]; l != nil && lang == i18n.Zh {
			zh := h.lastZh[t]
			if zh == nil {
				zh = encode(t, l)
				h.lastZh[t] = zh
			}
			if zh != nil {
				f = zh
			}
		}
		current = append(current, rename(t, f))
	}
	return c, current
}

// rename changes a message of the form "topic@user", sent to one person only, back to the original topic name, so the web page need not care whose it is
func rename(topic string, frame []byte) []byte {
	i := strings.IndexByte(topic, '@')
	if i < 0 {
		return frame
	}
	return append([]byte("event: "+topic[:i]), frame[len("event: "+topic):]...)
}

func (h *Hub) unsubscribe(c *sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drop(c)
}

func (h *Hub) Routes(mux *http.ServeMux) { mux.HandleFunc("GET /api/v1/stream", h.serve) }

func (h *Hub) Run(context.Context) error { return nil }

func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	conn := httpx.NewSSE(w)
	ok := func(string) bool { return true }
	if h.Topics != nil {
		ok = h.Topics(r)
	}
	c, current := h.subscribeIn(ok, i18n.Lang(r))
	defer h.unsubscribe(c)
	if conn.Send(append(current, []byte("retry: 2000\n\n"))...) != nil {
		return
	}

	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			if conn.Send(httpx.Ping) != nil {
				return
			}
		case <-c.wake:
			if frames := c.take(); len(frames) > 0 && conn.Send(frames...) != nil {
				return
			}
		}
	}
}
