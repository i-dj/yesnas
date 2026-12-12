package auth

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"
)

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db} }

type user struct {
	id         int64
	name       string
	salt, hash []byte
	role       string
	on         bool
	perm       Own    // own permission settings, not including the groups'
	secret     []byte // two-step verification secret; empty means not enabled
	step       int64
	recovery   []byte
}

type session struct {
	id      int64
	role    string
	perm    Perm // actual permissions, including the groups'
	own     Own  // own settings read from the database
	name    string
	expires time.Time
	checked time.Time // last time the database was asked
}

func (s *Store) empty(ctx context.Context) (bool, error) {
	var any bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&any)
	return !any, err
}

// find returns an empty user when not found; that is not an error.
func (s *Store) find(ctx context.Context, name string) (u user, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT id, name, salt, hash, role, enabled, perms, totp, totp_step, recovery FROM users WHERE lower(name) = lower($1)`, name).Scan(&u.id, &u.name, &u.salt, &u.hash, &u.role, &u.on, jsonOf(&u.perm), &u.secret, &u.step, &u.recovery)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return u, err
}

func (s *Store) create(ctx context.Context, name, fullName, role string, perm Own, salt, hash []byte, email string) (id int64, err error) {
	err = s.db.QueryRowContext(ctx, `INSERT INTO users (name, role, perms, salt, hash, email, full_name) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, name, role, jsonOf(&perm), salt, hash, email, fullName).Scan(&id)
	return id, err
}

func (s *Store) open(ctx context.Context, token []byte, userID int64, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token, user_id, expires_at) VALUES ($1, $2, $3)`, token, userID, expires)
	return err
}

func (s *Store) session(ctx context.Context, token []byte) (out session, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT u.id, u.name, u.role, u.perms, s.expires_at FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token = $1 AND s.expires_at > now() AND u.enabled`, token).Scan(&out.id, &out.name, &out.role, jsonOf(&out.own), &out.expires)
	return out, err
}

func (s *Store) close(ctx context.Context, token []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token = $1 OR expires_at < now()`, token)
	return err
}

// Reset deletes the account and all logins; setup starts over the next time the web page is opened.
func (s *Store) Reset(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `TRUNCATE users CASCADE`)
	return err
}

// jsonOf stores permissions in the database as JSON and reads them back.
func jsonOf(p *Own) any { return permJSON{p} }

type permJSON struct{ p *Own }

func (j permJSON) Value() (driver.Value, error) {
	b, err := json.Marshal(j.p.Clean())
	return string(b), err
}

func (j permJSON) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	case nil:
		*j.p = Own{}
		return nil
	}
	if err := json.Unmarshal(b, j.p); err != nil {
		return err
	}
	*j.p = j.p.Clean()
	return nil
}
