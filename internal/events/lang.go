package events

import (
	"context"
	"strings"

	"yesnas/internal/i18n"
)

// Events are stored in English and translated when read, according to the viewer's language.

// In translates an event into lang; the source, content and how to handle it are translated, while the actor is a user name and is not.
func (e Event) In(lang string) Event {
	e.Kind = e.Source
	if lang != i18n.Zh {
		return e
	}
	e.Source, e.Message, e.Hint = i18n.T(lang, e.Source), Text(lang, e.Message), Text(lang, e.Hint)
	return e
}

// Text translates a piece of text: first as a whole; when that finds nothing it tries line by line and
// sentence by sentence, and keeps the result with the least English left.
func Text(lang, s string) string {
	if lang != i18n.Zh || s == "" {
		return s
	}
	best := i18n.T(lang, s)
	if best != s {
		return best
	}
	try := func(t string) {
		if Latin(t) < Latin(best) {
			best = t
		}
	}
	if strings.Contains(s, "\n") {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			lines[i] = Text(lang, l)
		}
		try(strings.Join(lines, "\n"))
		return best
	}
	if parts := strings.SplitAfter(s, ". "); len(parts) > 1 {
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, Text(lang, p))
			}
		}
		try(strings.Join(out, ""))
	}
	return best
}

// Latin is the number of ASCII letters in s, used to compare which translation is more complete.
func Latin(s string) int {
	n := 0
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			n++
		}
	}
	return n
}

// List is a list of events, translated for each connection's language when pushed.
type List []Event

func (l List) Localize(lang string) any { return localize(l, lang) }

func localize(list []Event, lang string) []Event {
	if lang != i18n.Zh {
		return list
	}
	out := make([]Event, len(list))
	for i, e := range list {
		out[i] = e.In(lang)
	}
	return out
}

// sourceFor turns the translated source sent back by the web page into the stored English; returns it unchanged if not recognized.
func (s *Service) sourceFor(ctx context.Context, lang, source string) string {
	if lang != i18n.Zh || source == "" || !i18n.HasHan(source) {
		return source
	}
	list, err := s.store.Sources(ctx)
	if err != nil {
		return source
	}
	for _, x := range list {
		if i18n.T(lang, x) == source {
			return x
		}
	}
	return source
}

// original finds the stored English of a translated event shown on the web page; returns it unchanged if not found.
func (s *Service) original(ctx context.Context, lang, source, msg string) (string, string) {
	if lang != i18n.Zh || !i18n.HasHan(msg) {
		return source, msg
	}
	rows, err := s.store.db.QueryContext(ctx, `SELECT source, message FROM events GROUP BY 1, 2 ORDER BY max(id) DESC LIMIT 5000`)
	if err != nil {
		return source, msg
	}
	defer rows.Close()
	for rows.Next() {
		var src, m string
		if rows.Scan(&src, &m) != nil {
			break
		}
		if i18n.T(lang, src) == source && Text(lang, m) == msg {
			return src, m
		}
	}
	return source, msg
}

// shapeIn translates the shape of a mute rule: # is replaced by a number so it can match the format, then changed back after translating.
func shapeIn(lang, shape string) string {
	if lang != i18n.Zh || shape == "" {
		return shape
	}
	const mark = "7310459"
	t := Text(lang, strings.ReplaceAll(shape, "#", mark))
	if !strings.Contains(t, mark) && strings.Contains(shape, "#") {
		return shape
	}
	return strings.ReplaceAll(t, mark, "#")
}
