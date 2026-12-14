// Package postgres opens the database and runs migrations.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lib/pq"
)

// Canceled is a failure only because the request was canceled (web page closed or page changed), and does not count as an error.
// When lib/pq cancels a query it does not return context.Canceled but the database's 57014.
func Canceled(err error) bool {
	var e *pq.Error
	return errors.Is(err, context.Canceled) || errors.As(err, &e) && e.Code == "57014"
}

//go:embed migrations/*.sql
var migrations embed.FS

// migrationLock ensures that instances started at the same time do not migrate twice.
const migrationLock = 7_305_001

func Open(ctx context.Context, url string) (*sql.DB, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// Enough that a few slow page loads can't hold every connection while sign-in checks wait
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := waitReady(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// waitReady waits for the database to be ready: at boot the database container may be a few seconds later than this program.
func waitReady(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		err := db.PingContext(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("connect database: %w", err)
		case <-time.After(time.Second):
			slog.Info("waiting for database")
		}
	}
}

// migrate runs the migrations not yet run, in file name order, and commits only if all succeed.
func migrate(ctx context.Context, db *sql.DB) error {
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	for _, f := range files {
		res, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (name) VALUES ($1) ON CONFLICT DO NOTHING`, f.Name())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		query, err := migrations.ReadFile("migrations/" + f.Name())
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(query)); err != nil {
			return fmt.Errorf("migration %s: %w", f.Name(), err)
		}
		slog.Info("migration applied", "name", f.Name())
	}
	return tx.Commit()
}
