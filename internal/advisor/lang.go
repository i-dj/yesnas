package advisor

import (
	"strings"

	"yesnas/internal/events"
	"yesnas/internal/i18n"
)

// Reports written by rules are in Chinese and translated on read into the viewer's language; AI-written ones are in the language of whoever saved the settings, and left as is if that can't be found.

func (c *Clean) in(lang string) *Clean {
	if c == nil || lang != i18n.Zh {
		return c
	}
	out := *c
	out.Summary = say(lang, c.Summary)
	out.Items = make([]Advice, len(c.Items))
	for i, a := range c.Items {
		a.Name, a.Why = say(lang, a.Name), say(lang, a.Why)
		out.Items[i] = a
	}
	return &out
}

func weeksIn(lang string, weeks []Week) []Week {
	if lang != i18n.Zh {
		return weeks
	}
	out := make([]Week, len(weeks))
	for i, w := range weeks {
		w.Title, w.Summary = say(lang, w.Title), say(lang, w.Summary)
		points := make([]Point, len(w.Points))
		for j, p := range w.Points {
			p.Title, p.Text = say(lang, p.Title), say(lang, p.Text)
			points[j] = p
		}
		w.Points = points
		out[i] = w
	}
	return out
}

// say translates a piece of text in the report: the whole sentence, sentence by sentence, then split on
// semicolons and commas and translate item by item, taking the result with the least English left.
func say(lang, s string) string {
	if lang != i18n.Zh || s == "" {
		return s
	}
	best := events.Text(lang, s)
	core, end := strings.CutSuffix(s, ".")
	for _, sep := range [][2]string{{"; ", "\uff1b"}, {", ", "\uff0c"}} {
		if best != s || !strings.Contains(core, sep[0]) {
			continue
		}
		parts := strings.Split(core, sep[0])
		for i, p := range parts {
			parts[i] = say(lang, p)
		}
		out := strings.Join(parts, sep[1])
		if end {
			out += "\u3002"
		}
		if events.Latin(out) < events.Latin(best) {
			best = out
		}
	}
	return best
}
