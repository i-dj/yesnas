package search

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// wish is what is understood from a sentence: "last week's videos", "recent image files", "archives over 1G".
type wish struct {
	ext      string    // regex of extensions; empty means any file
	look     bool      // wants images or videos, which can also be searched by picture
	from, to time.Time // modification time; zero value means unlimited
	min      int64     // minimum size
	big      bool      // largest first, otherwise newest first
	rest     []string  // remaining words, which must be in the path
}

// either joins a Chinese and an English pattern
func either(zh, en string) *regexp.Regexp {
	switch {
	case zh == "":
		return regexp.MustCompile(en)
	case en == "":
		return regexp.MustCompile(zh)
	}
	return regexp.MustCompile(zh + "|" + en)
}

// Earlier ones are recognized first; put longer phrasings first.
var kinds = func() []kind {
	list := []kind{
		{`\bdisk images?\b|\bisos?\b`, `iso|img|dmg`, false, nil},
		{`\be-?books?\b`, `epub|mobi|azw3?`, false, nil},
		{`\barchives?\b`, `zip|rar|7z|tar|gz|tgz|xz|bz2|zst`, false, nil},
		{`\binstallers?\b`, `exe|msi|dmg|pkg|deb|rpm|apk|appimage`, false, nil},
		{`\bvideos?\b|\bmovies?\b`, `mp4|mov|mkv|avi|webm|m4v|wmv|flv`, true, nil},
		{`\bphotos?\b|\bpictures?\b|\bimages?\b`, `jpe?g|png|webp|heic|heif|avif|bmp|tiff?|gif`, true, nil},
		{`\bmusic\b|\bsongs?\b|\baudio\b`, `mp3|flac|m4a|wav|aac|ogg|ape|opus`, false, nil},
		{`\bexcel\b|\bspreadsheets?\b`, `xlsx?|csv|numbers`, false, nil},
		{`\bppt\b|\bpowerpoint\b|\bslides\b`, `pptx?|key`, false, nil},
		{`\bpdfs?\b`, `pdf`, false, nil},
		{`\bword\b`, `docx?`, false, nil},
		{`\bdocuments?\b`, `docx?|xlsx?|pptx?|pdf|txt|md|pages`, false, nil},
	}
	for i := range list {
		list[i].say = either(zhKinds[i], list[i].en)
	}
	return list
}()

type kind struct {
	en   string
	ext  string
	look bool
	say  *regexp.Regexp
}

var (
	anyFile  = either(zhAnyFile, `\bfiles?\b`)
	lastDays = either(zhLastDays, `\b(?:last|past)\s+(\d{1,4})\s+(day|week|month|year)s?\b`)
	newest   = either(zhNewest, `\brecent(?:ly)?\b|\blatest\b|\bnewest\b`)
	atLeast  = regexp.MustCompile(`(?:` + zhAtLeast + `|\b(?:over|larger than|bigger than)\s)\s*(\d{1,5})\s*(g|m|t)b?`)
	biggest  = either(zhBiggest, `\b(?:largest|biggest|large|big)\b`)
	bigWords = either(zhBig, `\b(?:largest|biggest|large|big)\b`)
	// words about how it came to be or what to do, not part of the file name
	filler = either(zhFiller, `\b(?:my|the|all|from|i|made|built|created|downloaded|uploaded|saved|modified|edited|changed|that|some|find|show|me)\b`)
)

// days: f gives the start and end; its argument is midnight today.
var days = func() []day {
	list := []day{
		{`\btoday\b`, func(d time.Time) (time.Time, time.Time) { return d, d.AddDate(0, 0, 1) }, nil},
		{`\byesterday\b`, func(d time.Time) (time.Time, time.Time) { return d.AddDate(0, 0, -1), d }, nil},
		{``, func(d time.Time) (time.Time, time.Time) { return d.AddDate(0, 0, -2), d.AddDate(0, 0, -1) }, nil},
		{`\bthis week\b`, func(d time.Time) (time.Time, time.Time) { m := monday(d); return m, m.AddDate(0, 0, 7) }, nil},
		{`\blast week\b`, func(d time.Time) (time.Time, time.Time) { m := monday(d); return m.AddDate(0, 0, -7), m }, nil},
		{`\bthis month\b`, func(d time.Time) (time.Time, time.Time) {
			m := d.AddDate(0, 0, 1-d.Day())
			return m, m.AddDate(0, 1, 0)
		}, nil},
		{`\blast month\b`, func(d time.Time) (time.Time, time.Time) {
			m := d.AddDate(0, 0, 1-d.Day())
			return m.AddDate(0, -1, 0), m
		}, nil},
		{`\bthis year\b`, func(d time.Time) (time.Time, time.Time) {
			y := d.AddDate(0, 0, 1-d.YearDay())
			return y, y.AddDate(1, 0, 0)
		}, nil},
		{`\blast year\b`, func(d time.Time) (time.Time, time.Time) {
			y := d.AddDate(0, 0, 1-d.YearDay())
			return y.AddDate(-1, 0, 0), y
		}, nil},
	}
	for i := range list {
		list[i].say = either(zhDays[i], list[i].en)
	}
	return list
}()

type day struct {
	en  string
	f   func(d time.Time) (time.Time, time.Time)
	say *regexp.Regexp
}

func monday(d time.Time) time.Time { return d.AddDate(0, 0, -(int(d.Weekday())+6)%7) }

// hear returns nil when no type can be heard or only "files" was said: then search by words only.
func hear(q string, now time.Time) *wish {
	if hasWild(q) {
		return nil
	}
	q = strings.ToLower(q)
	var w wish
	// remove the recognized parts from the sentence
	take := func(re *regexp.Regexp) []string {
		m := re.FindStringSubmatch(q)
		if m != nil {
			q = re.ReplaceAllString(q, " ")
		}
		return m
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	timed := false
	if m := take(lastDays); m != nil {
		num, unit := m[1]+m[3], m[2]+m[4]
		n, err := strconv.Atoi(num)
		if err != nil {
			n = zhDigits[num]
		}
		if u, ok := zhUnits[unit]; ok {
			unit = u
		}
		switch unit {
		case "week":
			w.from = today.AddDate(0, 0, -7*n)
		case "month":
			if w.from = today.AddDate(0, -n, 0); num == zhHalf {
				w.from = today.AddDate(0, 0, -15)
			}
		case "year":
			if w.from = today.AddDate(-n, 0, 0); num == zhHalf {
				w.from = today.AddDate(0, -6, 0)
			}
		default:
			w.from = today.AddDate(0, 0, -n)
		}
		timed = true
	}
	for _, d := range days {
		if !timed && take(d.say) != nil {
			w.from, w.to = d.f(today)
			timed = true
		}
	}
	timed = take(newest) != nil || timed
	if m := take(atLeast); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		w.min, w.big = n*map[string]int64{"m": 1e6, "g": 1e9, "t": 1e12}[m[2]], true
	}
	if m := biggest.FindString(q); m != "" {
		// keep "files" in "large files"; it is recognized later
		q, w.big = strings.Replace(q, m, " "+strings.TrimPrefix(m, zhBigWord), 1), true
		q = bigWords.ReplaceAllString(q, " ")
	}
	var ext []string
	for _, k := range kinds {
		if take(k.say) != nil {
			ext = append(ext, k.ext)
			w.look = w.look || k.look
		}
	}
	file := take(anyFile) != nil
	if len(ext) == 0 && !(file && (timed || w.big)) {
		return nil
	}
	if len(ext) > 0 {
		w.ext = `\.(` + strings.Join(ext, "|") + `)$`
	}
	for _, x := range strings.Fields(filler.ReplaceAllString(q, " ")) {
		if x = strings.TrimSuffix(x, zhIn); x != "" { // "in the storage pool"
			w.rest = append(w.rest, x)
		}
	}
	if len(w.rest) > 8 {
		return nil
	}
	return &w
}

func milli(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func (w *wish) holds(h Hit) bool {
	return (w.from.IsZero() || h.Modified >= milli(w.from)) && (w.to.IsZero() || h.Modified < milli(w.to)) && h.Size >= w.min &&
		(w.ext == "" || regexp.MustCompile(`(?i)`+w.ext).MatchString(h.Name))
}
