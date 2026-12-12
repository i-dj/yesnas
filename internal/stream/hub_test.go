package stream

import "testing"

func TestNewSubscriberGetsCurrentState(t *testing.T) {
	h := NewHub()
	h.Publish("a", 1)
	h.Publish("a", 2)
	_, current := h.subscribe(all)
	if len(current) != 1 || string(current[0]) != "event: a\ndata: 2\n\n" {
		t.Fatalf("current = %q", current)
	}
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	h := NewHub()
	ch, _ := h.subscribe(all)
	for i := range backlog + 1 {
		h.Publish("a", i)
	}
	if h.Watched() {
		t.Fatal("slow subscriber still registered")
	}
	n := 0
	for range ch { // closed; ends once the backlog is read
		n++
	}
	if n != backlog {
		t.Fatalf("drained %d messages, want %d", n, backlog)
	}
	h.unsubscribe(ch) // unsubscribing twice should not panic
}

func all(string) bool { return true }

type words []string

func (w words) Localize(lang string) any {
	if lang == "zh" {
		return []string{"你好"}
	}
	return w
}

func TestLocalized(t *testing.T) {
	h := NewHub()
	h.Publish("a", words{"hi"})
	_, zh := h.subscribeIn(all, "zh")
	_, en := h.subscribeIn(all, "en")
	if string(zh[0]) != "event: a\ndata: [\"你好\"]\n\n" || string(en[0]) != "event: a\ndata: [\"hi\"]\n\n" {
		t.Fatalf("zh = %q, en = %q", zh, en)
	}
	h.Local = map[string]func(any, string) any{"b": func(v any, lang string) any { return lang }}
	zc, _ := h.subscribeIn(all, "zh")
	ec, _ := h.subscribeIn(all, "en")
	h.Publish("b", "x")
	if m := <-zc; string(m.frame) != "event: b\ndata: \"zh\"\n\n" {
		t.Fatalf("local zh = %q", m.frame)
	}
	if m := <-ec; string(m.frame) != "event: b\ndata: \"x\"\n\n" {
		t.Fatalf("local en = %q", m.frame)
	}
}
