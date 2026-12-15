package metrics

import (
	"context"
	"database/sql"
	"time"
)

// Store saves the minute averages into PostgreSQL.
type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) Save(ctx context.Context, m Sample) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO metrics_minute (at, cpu, mem, down, up, read, write, temp, gpu)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (at) DO NOTHING`,
		time.UnixMilli(m.T), m.CPU, m.Mem, m.Down, m.Up, m.Read, m.Write, m.Temp, m.GPU)
	return err
}

func (s *Store) Since(ctx context.Context, t time.Time) ([]Sample, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT at, cpu, mem, down, up, read, write, temp, gpu
		FROM metrics_minute WHERE at >= $1 ORDER BY at`, t)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sample
	for rows.Next() {
		var m Sample
		var at time.Time
		if err := rows.Scan(&at, &m.CPU, &m.Mem, &m.Down, &m.Up, &m.Read, &m.Write, &m.Temp, &m.GPU); err != nil {
			return nil, err
		}
		m.T = at.UnixMilli()
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Prune(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM metrics_minute WHERE at < $1`, before)
	return err
}
