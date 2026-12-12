// Package i18n translates user-facing English text into Chinese.
//
// Code is written in English. Chinese is registered in zh_*.go, keyed by the
// English sentence as it appears in code, fmt verbs (%s, %d, …) included.
// Call T at the exits (errors returned by the API, events, notifications): it
// looks up the whole sentence first, then tries the format patterns, and
// translates whatever filled a %s (often an error from a lower layer) too.
// Anything not registered is returned unchanged.
package i18n

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	Zh = "zh"
	En = "en"
	// Cookie is set by the web page from the user's choice, so addresses the
	// browser opens directly (the WebDAV page, downloads) carry it too.
	Cookie = "yesnas-lang"
)

// Lang returns the language a request wants: the web page's cookie, else the
// browser's Accept-Language. Chinese is the default.
func Lang(r *http.Request) string {
	if c, err := r.Cookie(Cookie); err == nil && (c.Value == Zh || c.Value == En) {
		return c.Value
	}
	return FromAccept(r.Header.Get("Accept-Language"))
}

// FromAccept picks by the first language in Accept-Language: Chinese or
// nothing means Chinese, anything else English.
func FromAccept(h string) string {
	first := strings.ToLower(strings.TrimSpace(strings.SplitN(strings.SplitN(h, ",", 2)[0], ";", 2)[0]))
	if first == "" || first == "*" || strings.HasPrefix(first, "zh") {
		return Zh
	}
	return En
}

// Header is the response header that records the language: Guard writes it
// and httpx.Fail translates by it, so the request need not be passed down.
const Header = "Content-Language"

// Of reads the language from the response headers.
func Of(w http.ResponseWriter) string { return w.Header().Get(Header) }

type pattern struct {
	re    *regexp.Regexp
	verbs []byte // the verb of each placeholder; s/v/w/q contents are translated too
	args  []int  // which fmt argument each placeholder holds, from 0
	out   string
	size  int // length without placeholders: longer ones are tried first, so "%s failed" can't win over "Couldn't create %s"
}

type table struct {
	exact    map[string]string
	patterns []pattern
}

var (
	mu     sync.RWMutex
	keys   = map[string]bool{} // registered English sentences
	toZh   = table{exact: map[string]string{}}
	toEn   = table{exact: map[string]string{}} // the other way, for text older versions stored in Chinese
	verbRe = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*\d*(\.\d+)?[sdvwqxfg]`)
)

// Add registers Chinese for a batch of English sentences. Keys may hold fmt
// verbs; the Chinese may reorder them with %[2]s.
func Add(m map[string]string) {
	mu.Lock()
	defer mu.Unlock()
	for en, zh := range m {
		keys[en] = true
		toZh.add(en, zh)
		if _, ok := toEn.exact[zh]; !ok {
			toEn.add(zh, en)
		}
	}
	for _, t := range []*table{&toZh, &toEn} {
		sort.SliceStable(t.patterns, func(i, j int) bool { return t.patterns[i].size > t.patterns[j].size })
	}
}

func (t *table) add(from, to string) {
	if !verbRe.MatchString(from) {
		t.exact[from] = to
		return
	}
	var verbs []byte
	var args []int
	var b strings.Builder
	b.WriteString("^")
	last, next := 0, 0
	for _, loc := range verbRe.FindAllStringSubmatchIndex(from, -1) {
		b.WriteString(regexp.QuoteMeta(from[last:loc[0]]))
		verb := from[loc[1]-1]
		verbs = append(verbs, verb)
		if loc[2] >= 0 { // %[n]s
			next, _ = strconv.Atoi(from[loc[2]+1 : loc[3]-1])
			next--
		}
		args = append(args, next)
		next++
		if verb == 'd' {
			b.WriteString(`(-?\d+)`)
		} else {
			b.WriteString(`([\s\S]*?)`)
		}
		last = loc[1]
	}
	b.WriteString(regexp.QuoteMeta(from[last:]))
	b.WriteString("$")
	// The result is always filled with strings.
	out := verbRe.ReplaceAllStringFunc(to, func(v string) string {
		if m := regexp.MustCompile(`^%(\[\d+\])?`).FindString(v); m != "" {
			return m + "s"
		}
		return "%s"
	})
	t.patterns = append(t.patterns, pattern{regexp.MustCompile(b.String()), verbs, args, out, len(verbRe.ReplaceAllString(from, ""))})
}

// T translates msg into lang. English, or anything not registered, comes back unchanged.
func T(lang, msg string) string {
	if lang != Zh || msg == "" {
		return msg
	}
	mu.RLock()
	defer mu.RUnlock()
	return toZh.translate(msg, 0)
}

// Back turns Chinese that older versions stored (events, task names, settings) into the English it now is.
// Text it can't match comes back unchanged.
func Back(msg string) string {
	if !HasHan(msg) {
		return msg
	}
	mu.RLock()
	defer mu.RUnlock()
	return toEn.translate(msg, 0)
}

// R translates into the request's language.
func R(r *http.Request, msg string) string { return T(Lang(r), msg) }

// F fills the format first and then translates, arguments included.
func F(lang, format string, a ...any) string { return T(lang, fmt.Sprintf(format, a...)) }

func (t *table) translate(msg string, depth int) string {
	if out, ok := t.exact[msg]; ok {
		return out
	}
	if depth > 4 {
		return msg
	}
	// Several lines (errors joined together, say) are translated one by one.
	if strings.Contains(msg, "\n") {
		lines := strings.Split(msg, "\n")
		for i, l := range lines {
			lines[i] = t.translate(l, depth+1)
		}
		return strings.Join(lines, "\n")
	}
	for _, p := range t.patterns {
		m := p.re.FindStringSubmatch(msg)
		if m == nil {
			continue
		}
		args := make([]any, len(m)-1)
		for i, v := range m[1:] {
			if p.verbs[i] != 'd' {
				v = t.translate(v, depth+1)
			}
			if p.args[i] < len(args) {
				args[p.args[i]] = v
			}
		}
		return fmt.Sprintf(p.out, args...)
	}
	stops := [][2]string{{".", "\u3002"}, {". ", "\u3002"}, {"; ", "\uff1b"}, {", ", "\uff0c"}}
	if t == &toEn {
		stops = [][2]string{{"\u3002", "."}, {"\u3002", ". "}, {"\uff1b", "; "}, {"\uff0c", ", "}, {"\u3001", ", "}}
	}
	// A full stop at the end: look up the sentence without it.
	if base, ok := strings.CutSuffix(msg, stops[0][0]); ok {
		if out := t.translate(base, depth+1); out != base {
			return strings.TrimSuffix(out, stops[0][1]) + stops[0][1]
		}
	}
	// Sentences joined together: split only when every part translates.
	for _, sep := range stops[1:] {
		if parts := strings.Split(msg, sep[0]); len(parts) > 1 {
			ok := true
			for i, p := range parts {
				out := t.translate(p, depth+1)
				ok = ok && out != p
				parts[i] = out
			}
			if ok {
				return strings.Join(parts, sep[1])
			}
		}
	}
	return msg
}

// Has reports that s has Chinese: registered whole, translatable through a
// pattern, or the first or second half of a joined message.
func Has(s string) bool {
	mu.RLock()
	ok := keys[s] || keys[s+"%s"] || keys["%s"+s]
	mu.RUnlock()
	return ok || T(Zh, s) != s
}

// Done reports that s needs no translation into Chinese: it is registered, or has no letters to translate.
func Done(s string) bool { return !hasLatin(s) || Has(s) }

// HasHan reports that s contains Chinese.
func HasHan(s string) bool {
	for _, r := range s {
		if r >= 0x3000 && r <= 0x9fff || r >= 0xff00 && r <= 0xffef {
			return true
		}
	}
	return false
}

func hasLatin(s string) bool {
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return true
		}
	}
	return false
}
