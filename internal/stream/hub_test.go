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

func TestSlowSubscriberSkipsToLatest(t *testing.T) {
	h := NewHub()
	c, _ := h.subscribe(all)
	for i := range 1000 {
		h.Publish("a", i)
		h.Publish("b", i)
	}
	if !h.Watched() {
		t.Fatal("slow subscriber was dropped")
	}
	got := c.take()
	if len(got) != 2 || string(got[0]) != "event: a\ndata: 999\n\n" || string(got[1]) != "event: b\ndata: 999\n\n" {
		t.Fatalf("pending = %q", got)
	}
	if len(c.take()) != 0 {
		t.Fatal("pending not emptied")
	}
	h.unsubscribe(c)
	h.unsubscribe(c) // unsubscribing twice should not panic
}

func TestOnlyAllowedTopicsQueued(t *testing.T) {
	h := NewHub()
	c, _ := h.subscribe(func(topic string) bool { return topic == "tasks@ann" })
	h.Publish("tasks", 1)
	h.Publish("tasks@bob", 2)
	h.Publish("tasks@ann", 3)
	got := c.take()
	if len(got) != 1 || string(got[0]) != "event: tasks\ndata: 3\n\n" {
		t.Fatalf("pending = %q", got)
	}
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
	if m := zc.take(); len(m) != 1 || string(m[0]) != "event: b\ndata: \"zh\"\n\n" {
		t.Fatalf("local zh = %q", m)
	}
	if m := ec.take(); len(m) != 1 || string(m[0]) != "event: b\ndata: \"x\"\n\n" {
		t.Fatalf("local en = %q", m)
	}
}
