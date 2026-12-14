package events

import (
	"context"
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

// Filter is the filter on the log page; an empty value means no limit.
type Filter struct {
	Level, Source, Text string
	From, To            int64  // Unix milliseconds, From inclusive and To exclusive
	Actor               string // actor; - means the system did it itself
}

func parseFilter(q url.Values) Filter {
	num := func(k string) int64 { n, _ := strconv.ParseInt(q.Get(k), 10, 64); return max(n, 0) }
	return Filter{q.Get("level"), q.Get("source"), strings.TrimSpace(q.Get("q")), num("from"), num("to"), q.Get("actor")}
}

// The arguments of where are $1 to $6, in the same order as args.
// level may list several, separated by commas: warn,error
const where = ` FROM events WHERE ($1 = '' OR level = ANY(string_to_array($1, ','))) AND ($2 = '' OR source = $2)
	AND ($3 = '' OR lower(message) LIKE '%' || lower($3) || '%')
	AND ($4::bigint = 0 OR at >= to_timestamp($4::bigint / 1000.0))
	AND ($5::bigint = 0 OR at < to_timestamp($5::bigint / 1000.0))
	AND ($6 = '' OR actor = $6 OR $6 = '-' AND actor = '')`

func (f Filter) args(more ...any) []any {
	return append([]any{f.Level, f.Source, like(f.Text), f.From, f.To, f.Actor}, more...)
}

// like escapes the LIKE wildcards so the text is matched as typed.
func like(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Count counts the matching events, stopping at upTo so a large log stays quick; n == upTo means at least that many.
func (s *Store) Count(ctx context.Context, f Filter, upTo int) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1`+where+` LIMIT $7) x`, f.args(upTo)...).Scan(&n)
	return
}

// Day is the count of each level on one day; the format of Day is 2006-01-02.
type Day struct {
	Day   string `json:"day"`
	Info  int    `json:"info"`
	OK    int    `json:"ok"`
	Warn  int    `json:"warn"`
	Error int    `json:"error"`
}

// Days counts per day in the zone time zone; days with no records are not returned.
func (s *Store) Days(ctx context.Context, zone string) ([]Day, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT to_char(at AT TIME ZONE $1, 'YYYY-MM-DD') AS day,
			count(*) FILTER (WHERE level = 'info'), count(*) FILTER (WHERE level = 'ok'),
			count(*) FILTER (WHERE level = 'warn'), count(*) FILTER (WHERE level = 'error')
		FROM events GROUP BY day ORDER BY day`, zone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Day{}
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Day, &d.Info, &d.OK, &d.Warn, &d.Error); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Slot is the count of each level in half an hour; T is the start time, in milliseconds.
type Slot struct {
	T     int64 `json:"t"`
	Info  int   `json:"info"`
	OK    int   `json:"ok"`
	Warn  int   `json:"warn"`
	Error int   `json:"error"`
}

// Recent counts the most recent day by half hour; slots with no records are not returned.
func (s *Store) Recent(ctx context.Context) ([]Slot, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT (floor(extract(epoch FROM at) / 1800) * 1800000)::bigint AS slot,
			count(*) FILTER (WHERE level = 'info'), count(*) FILTER (WHERE level = 'ok'),
			count(*) FILTER (WHERE level = 'warn'), count(*) FILTER (WHERE level = 'error')
		FROM events WHERE at > now() - interval '25 hours' GROUP BY slot ORDER BY slot`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Slot{}
	for rows.Next() {
		var x Slot
		if err := rows.Scan(&x.T, &x.Info, &x.OK, &x.Warn, &x.Error); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) Sources(ctx context.Context) ([]string, error) {
	return s.distinct(ctx, `SELECT DISTINCT source FROM events ORDER BY source`)
}

// Actors are the actors that appear in the records
func (s *Store) Actors(ctx context.Context) ([]string, error) {
	return s.distinct(ctx, `SELECT DISTINCT actor FROM events WHERE actor <> '' ORDER BY actor`)
}

func (s *Store) distinct(ctx context.Context, query string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// location reads the browser's time zone, using UTC if it is not recognized.
func location(r *http.Request) *time.Location {
	name := r.URL.Query().Get("tz")
	if l, err := time.LoadLocation(name); err == nil && name != "Local" {
		return l
	}
	return time.UTC
}

// stats is what the log page chart and filters show; counting a large log takes a while, so it is kept for statsFor.
type stats struct {
	at      time.Time
	days    []Day
	recent  []Slot
	sources []string
	actors  []string
}

// load returns the stats for a time zone; one request counts at a time and the others reuse its result.
func (s *Service) load(ctx context.Context, zone string) (stats, error) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if c, ok := s.cached[zone]; ok && time.Since(c.at) < statsFor {
		return c, nil
	}
	var c stats
	var err error
	if c.days, err = s.store.Days(ctx, zone); err != nil {
		return c, fmt.Errorf("days: %w", err)
	}
	if c.recent, err = s.store.Recent(ctx); err != nil {
		return c, fmt.Errorf("recent: %w", err)
	}
	if c.sources, err = s.store.Sources(ctx); err != nil {
		return c, fmt.Errorf("sources: %w", err)
	}
	if c.actors, err = s.store.Actors(ctx); err != nil {
		return c, fmt.Errorf("actors: %w", err)
	}
	c.at = time.Now()
	if s.cached == nil {
		s.cached = map[string]stats{}
	}
	s.cached[zone] = c
	return c, nil
}

// forget drops the kept stats after events were deleted.
func (s *Service) forget() {
	s.statsMu.Lock()
	s.cached = nil
	s.statsMu.Unlock()
}

func (s *Service) stats(w http.ResponseWriter, r *http.Request) {
	c, err := s.load(r.Context(), location(r).String())
	if err != nil {
		fail(w, "event stats", err)
		return
	}
	sources := c.sources
	if lang := i18n.Lang(r); lang == i18n.Zh {
		sources = make([]string, len(c.sources))
		for i, x := range c.sources {
			sources[i] = i18n.T(lang, x)
		}
	}
	httpx.JSON(w, map[string]any{"days": c.days, "recent": c.recent, "sources": sources, "actors": c.actors})
}

var levelName = map[Level]string{Info: "Info", OK: "Success", Warn: "Warning", Error: "Error"}

// export downloads all the filtered log, reading in batches.
func (s *Service) export(w http.ResponseWriter, r *http.Request) {
	f, loc, lang := parseFilter(r.URL.Query()), location(r), i18n.Lang(r)
	f.Source = s.sourceFor(r.Context(), lang, f.Source)
	list, err := s.store.List(r.Context(), f, 0, maxLimit)
	if err != nil {
		fail(w, "export events", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="nas-logs-%s.csv"`, time.Now().In(loc).Format(time.DateOnly)))
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // Excel uses it to recognize UTF-8
	c := csv.NewWriter(w)
	defer c.Flush()
	_ = c.Write([]string{i18n.T(lang, "Time"), i18n.T(lang, "Level"), i18n.T(lang, "Source"), i18n.T(lang, "By"), i18n.T(lang, "Message")})
	for len(list) > 0 {
		for _, e := range list {
			e = e.In(lang)
			_ = c.Write([]string{time.UnixMilli(e.T).In(loc).Format(time.DateTime), i18n.T(lang, levelName[e.Level]), e.Source, e.Actor, plain(e.Message)})
		}
		if len(list) < maxLimit {
			return
		}
		if list, err = s.store.List(r.Context(), f, list[len(list)-1].ID, maxLimit); err != nil {
			slog.Error("export events", "err", err)
			panic(http.ErrAbortHandler) // let the browser know the file is incomplete
		}
	}
}

// plain stops spreadsheet software from running the content as a formula.
func plain(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func fail(w http.ResponseWriter, what string, err error) {
	slog.Error(what, "err", err)
	httpx.Fail(w, http.StatusInternalServerError, "Couldn't read the logs")
}
