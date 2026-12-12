package auth

// Password recovery: when a sender email is configured, users can apply with a username or email, and the reset link is sent to the email.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

const (
	resetLife = 30 * time.Minute // how long a link stays valid
	resetGap  = 30 * time.Second // minimum wait between two applications from the same address
)

type resetTicket struct {
	id    int64
	until time.Time
}

// recovery holds reset links not yet used, storing only hashes; they become invalid after a restart, so just apply again
type recovery struct {
	mu      sync.Mutex
	tickets map[[32]byte]resetTicket
	asked   map[string]time.Time
}

// recoverable means the password can be recovered: a sender email is already configured
func (s *Service) recoverable() bool {
	return s.CanRecover != nil && s.SendRecover != nil && s.CanRecover()
}

func (s *Service) forgot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Who string `json:"who"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil || strings.TrimSpace(in.Who) == "" {
		httpx.Fail(w, http.StatusBadRequest, "Enter your user name or email")
		return
	}
	if !s.recoverable() {
		httpx.Fail(w, http.StatusConflict, "Outgoing email isn't set up. Ask an admin to reset your password")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	s.reset.mu.Lock()
	if s.reset.asked == nil {
		s.reset.asked, s.reset.tickets = map[string]time.Time{}, map[[32]byte]resetTicket{}
	}
	for k, t := range s.reset.asked {
		if now.Sub(t) > resetGap {
			delete(s.reset.asked, k)
		}
	}
	if _, busy := s.reset.asked[ip]; busy {
		s.reset.mu.Unlock()
		httpx.Fail(w, http.StatusTooManyRequests, "Too many requests. Try again in 30 seconds")
		return
	}
	s.reset.asked[ip] = now
	s.reset.mu.Unlock()

	who := strings.ToLower(strings.TrimSpace(in.Who))
	users, err := s.store.list(r.Context())
	if err != nil {
		unavailable(w, err)
		return
	}
	for _, u := range users {
		if !u.On || u.Email == "" || strings.ToLower(u.Name) != who && strings.ToLower(u.Email) != who {
			continue
		}
		token := rand.Text()
		s.reset.mu.Lock()
		for k, t := range s.reset.tickets { // keep only the newest link per user
			if t.id == u.ID || now.After(t.until) {
				delete(s.reset.tickets, k)
			}
		}
		s.reset.tickets[sha256.Sum256([]byte(token))] = resetTicket{u.ID, now.Add(resetLife)}
		s.reset.mu.Unlock()
		// send in the background: whether or not the account exists, the reply is equally fast
		lang := i18n.Lang(r)
		go func(u User) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := s.SendRecover(ctx, u, token, lang); err != nil {
				slog.Warn("recover mail", "user", u.Name, "err", err)
				s.rec.Record(events.Warn, "Accounts", fmt.Sprintf("Couldn't send the password reset email to %s: %s", u.Name, err.Error()))
				return
			}
			s.rec.Record(events.Info, "Accounts", u.Name+" requested a password reset. A reset link was emailed")
		}(u)
		break
	}
	// don't say whether the account exists, so it can't be used to probe
	httpx.JSON(w, struct{}{})
}

func (s *Service) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := CheckPassword(in.Password); err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	key := sha256.Sum256([]byte(in.Token))
	s.reset.mu.Lock()
	t, ok := s.reset.tickets[key]
	if ok {
		delete(s.reset.tickets, key) // can be used only once
	}
	s.reset.mu.Unlock()
	if !ok || time.Now().After(t.until) {
		httpx.Fail(w, http.StatusGone, "This link has expired. Request a new password reset")
		return
	}
	var err error
	// change the share password first: if it fails, the web password stays unchanged, keeping both the same
	if s.OnPassword != nil {
		err = s.OnPassword(context.WithoutCancel(r.Context()), t.id, in.Password)
	}
	if err == nil {
		err = s.SetPassword(r, t.id, in.Password)
	}
	if err != nil {
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	s.rec.Record(events.OK, "Accounts", "Password reset by email")
	if s.PasswordChanged != nil {
		s.PasswordChanged(t.id)
	}
	httpx.JSON(w, struct{}{})
}
