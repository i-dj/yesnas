package tasks

import (
	"context"
	"database/sql"
	"time"

	"github.com/lib/pq"
)

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) Save(ctx context.Context, t Task) error {
	end := sql.NullTime{Time: time.UnixMilli(t.End), Valid: t.End > 0}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO tasks (id, key, source, name, detail, state, error, started_at, ended_at, by_name)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (id) DO UPDATE SET name = $4, detail = $5, state = $6, error = $7, ended_at = $9`,
		t.ID, t.key, t.Source, t.Name, t.Detail, t.State, t.Error, time.UnixMilli(t.Start), end, t.By)
	return err
}

func (s *Store) Delete(ctx context.Context, ids []int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = ANY($1)`, pq.Array(ids))
	return err
}

// List returns all records, newest first.
func (s *Store) List(ctx context.Context) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, key, source, name, detail, state, error, started_at, ended_at, by_name FROM tasks ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var t Task
		var start time.Time
		var end sql.NullTime
		if err := rows.Scan(&t.ID, &t.key, &t.Source, &t.Name, &t.Detail, &t.State, &t.Error, &start, &end, &t.By); err != nil {
			return nil, err
		}
		t.Start = start.UnixMilli()
		if end.Valid {
			t.End = end.Time.UnixMilli()
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
