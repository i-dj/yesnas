package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"yesnas/internal/events"
)

var (
	ErrLogin  = errors.New("Incorrect user name or password")
	ErrLocked = errors.New("Too many wrong attempts. Try again in 30 minutes")
	ErrRemote = errors.New("This account can only be used on the local network")
)

// secret makes the password digests remembered in memory useless once this run ends.
var secret = []byte(rand.Text())

// Verify verifies logins that carry the password on every request (WebDAV), and returns the user ID. Ordinary members are also allowed.
// Computing a password is slow, so verified ones are remembered; the database is still checked every time, so a changed password or disabled account takes effect immediately.
func (s *Service) Verify(ctx context.Context, ip, name, password string) (int64, error) {
	if name == "" || len(name) > 200 || password == "" || len(password) > maxLength {
		return 0, ErrLogin
	}
	u, err := s.store.find(ctx, name)
	if err != nil {
		return 0, err
	}
	// WebDAV can't enter a verification code: with two-step verification it only works at home or through Tailscale, otherwise knowing the password would bypass it
	far := !inside(ctx, ip)
	if len(u.secret) > 0 && far {
		return 0, ErrLogin
	}
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(password))
	sum := h.Sum(u.hash)
	if old, ok := s.known.Load(u.id); ok && u.on && subtle.ConstantTimeCompare(old.([]byte), sum) == 1 {
		return s.reach(ctx, u, ip)
	}
	from := ip

	ip = "dav " + bucket(ip) // counted separately from web login: when a device holds an old password, the web page isn't locked out too
	acct := "dav @" + strings.ToLower(name)
	s.hashing.Lock()
	defer s.hashing.Unlock()
	now := time.Now()
	f, a := s.counter(ip, now), s.counter(acct, now)
	if s.guard.Load() && (f.n >= maxFails || far && a.n >= maxAccount) {
		return 0, ErrLocked
	}
	if subtle.ConstantTimeCompare(derive(password, u.salt), u.hash) != 1 {
		f.n, f.until = f.n+1, now.Add(lockFor)
		s.fails[ip] = f
		if f.n == maxFails && s.guard.Load() {
			s.rec.Record(events.Warn, "Accounts", ip[4:]+" entered wrong WebDAV passwords too many times. Sign-in paused for 30 minutes")
		}
		if far && u.id != 0 {
			a.n, a.until = a.n+1, now.Add(lockFor)
			s.fails[acct] = a
		}
		return 0, ErrLogin
	}
	delete(s.fails, ip)
	if !u.on {
		return 0, ErrLogin
	}
	s.known.Store(u.id, bytes.Clone(sum))
	return s.reach(ctx, u, from)
}

// reach checks after the password is right whether it may be used from here: an account not allowed from the internet can only be used on the LAN
func (s *Service) reach(ctx context.Context, u user, ip string) (int64, error) {
	if !inside(ctx, ip) && !s.Effective(u.id, u.role, u.perm).Remote {
		return 0, ErrRemote
	}
	return u.id, nil
}
