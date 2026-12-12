package events

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"yesnas/internal/i18n"
)

// hanRows matches rows that still hold Chinese (a PostgreSQL regular expression).
const hanRows = `[\u3000-\u9fff\uff00-\uffef]` // PostgreSQL reads the \u escapes

// English turns text that older versions stored in Chinese into the English it now is, so both languages can
// read it. A value that can't be translated completely is left as it was. It runs at every start and costs
// little once nothing is left to convert.
func English(ctx context.Context, db *sql.DB, table, key string, columns ...string) error {
	where := make([]string, len(columns))
	for i, c := range columns {
		where[i] = c + " ~ $1"
	}
	rows, err := db.QueryContext(ctx, "SELECT "+key+", "+strings.Join(columns, ", ")+" FROM "+table+" WHERE "+strings.Join(where, " OR "), hanRows)
	if err != nil {
		return err
	}
	type row struct {
		id   any
		vals []string
	}
	var list []row
	for rows.Next() {
		r := row{vals: make([]string, len(columns))}
		dest := []any{&r.id}
		for i := range r.vals {
			dest = append(dest, &r.vals[i])
		}
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	set := make([]string, len(columns))
	for i, c := range columns {
		set[i] = c + " = $" + strconv.Itoa(i+2)
	}
	update := "UPDATE " + table + " SET " + strings.Join(set, ", ") + " WHERE " + key + " = $1"
	for _, r := range list {
		changed := false
		args := []any{r.id}
		for _, v := range r.vals {
			if en := Back(v); en != v {
				v, changed = en, true
			}
			args = append(args, v)
		}
		if !changed {
			continue
		}
		if _, err := db.ExecContext(ctx, update, args...); err != nil {
			return err
		}
	}
	return nil
}

// Back is the English of text an older version stored in Chinese; text that can't be translated completely
// comes back unchanged, since half-translated text reads badly in both languages.
func Back(s string) string {
	if !i18n.HasHan(s) {
		return s
	}
	en := i18n.Back(s)
	if i18n.HasHan(en) && strings.Contains(s, "\n") {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			lines[i] = i18n.Back(l)
		}
		en = strings.Join(lines, "\n")
	}
	if i18n.HasHan(en) {
		return s
	}
	return en
}
