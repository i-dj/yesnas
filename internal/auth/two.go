package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
)

// Two-step verification: after the password is right, a 6-digit number from the phone authenticator is also needed (TOTP, RFC 6238).
// There is a single recovery code, for logging in when the phone is lost; once used, two-step verification is turned off.

const (
	period     = 30 // seconds
	secretSize = 20
)

var (
	errCode   = errors.New("The verification code is incorrect or has already been used")
	errCoding = errors.New("Too many incorrect verification codes. Try again in 30 minutes")
)

func totp(secret []byte, step int64) string {
	h := hmac.New(sha1.New, secret)
	_ = binary.Write(h, binary.BigEndian, step)
	sum := h.Sum(nil)
	at := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[at:])&0x7fffffff%1_000_000)
}

// matchStep returns which time step code belongs to; the phone's clock may be off by half a minute; after and earlier steps are already used. 0 means wrong.
func matchStep(secret []byte, code string, now time.Time, after int64) (found int64) {
	at := now.Unix() / period
	for step := at - 1; step <= at+1; step++ {
		if subtle.ConstantTimeCompare([]byte(totp(secret, step)), []byte(code)) == 1 && step > after {
			found = step
		}
	}
	return found
}

// tidyCode removes spaces and dashes.
func tidyCode(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, strings.ToUpper(s))
}

func hashCode(code string) []byte {
	sum := sha256.Sum256([]byte(code))
	return sum[:]
}

// checkCode verifies u's verification code or recovery code. Wrong attempts are counted per account: someone who already knows the password can't keep guessing by changing address. Take hashing first.
func (s *Service) checkCode(ctx context.Context, u user, code string) error {
	key, now := fmt.Sprint("code ", u.id), time.Now()
	f := s.fails[key]
	if now.After(f.until) {
		f = failures{}
	}
	if f.n >= maxFails {
		return errCoding
	}
	code = tidyCode(code)
	if step := matchStep(u.secret, code, now, u.step); step > 0 {
		delete(s.fails, key)
		return s.store.usedStep(ctx, u.id, step)
	}
	if len(u.recovery) > 0 && subtle.ConstantTimeCompare(hashCode(code), u.recovery) == 1 {
		delete(s.fails, key)
		s.rec.Record(events.Warn, "Accounts", u.name+" used a recovery code. Two-factor authentication is now off")
		return s.DropTwo(ctx, u.id)
	}
	f.n, f.until = f.n+1, now.Add(lockFor)
	s.fails[key] = f
	if f.n == maxFails {
		s.rec.Record(events.Warn, "Accounts", u.name+" entered too many incorrect verification codes. Sign-in paused for 30 minutes. Someone may know the password, so change it soon")
	}
	return errCode
}

// DropTwo turns off a user's two-step verification.
func (s *Service) DropTwo(ctx context.Context, id int64) error {
	defer s.forget()
	return s.store.setTwo(ctx, id, nil, nil, 0)
}

type twoForm struct {
	Password string
	Secret   string // empty means step one: just a new secret is wanted
	Code     string
}

// me finds the current logged-in user and verifies their password. Take hashing first.
func (s *Service) me(w http.ResponseWriter, r *http.Request, password string) (u user, ok bool) {
	name, err := s.who(r)
	if err != nil {
		unavailable(w, err)
		return u, false
	}
	if name == "" {
		httpx.Fail(w, http.StatusUnauthorized, "Sign in first")
		return u, false
	}
	return s.check(w, r, name, password, "Incorrect password")
}

func (s *Service) twoOn(w http.ResponseWriter, r *http.Request) {
	var in twoForm
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil || len(in.Password) > maxLength {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	s.hashing.Lock()
	defer s.hashing.Unlock()
	u, ok := s.me(w, r, in.Password)
	if !ok {
		return
	}
	if len(u.secret) > 0 {
		httpx.Fail(w, http.StatusConflict, "Two-factor authentication is already on")
		return
	}
	if in.Secret == "" {
		b := make([]byte, secretSize)
		_, _ = rand.Read(b)
		httpx.JSON(w, map[string]string{"secret": base32.StdEncoding.EncodeToString(b)})
		return
	}
	secret, err := base32.StdEncoding.DecodeString(in.Secret)
	if err != nil || len(secret) != secretSize {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	step := matchStep(secret, tidyCode(in.Code), time.Now(), 0)
	if step == 0 {
		httpx.Fail(w, http.StatusConflict, "Incorrect code. Enter the latest 6-digit code from your phone")
		return
	}
	code := rand.Text()[:16]
	err = s.store.setTwo(r.Context(), u.id, secret, hashCode(code), step)
	if err == nil {
		err = s.signOut(r.Context(), u.id, r)
	}
	if err != nil {
		unavailable(w, err)
		return
	}
	s.rec.Record(events.OK, "Accounts", u.name+" turned on two-factor authentication")
	httpx.JSON(w, map[string]string{"recovery": code[:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:]})
}

func (s *Service) twoOff(w http.ResponseWriter, r *http.Request) {
	var in twoForm
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil || len(in.Password) > maxLength {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	s.hashing.Lock()
	defer s.hashing.Unlock()
	u, ok := s.me(w, r, in.Password)
	if !ok {
		return
	}
	if len(u.secret) > 0 {
		if err := s.checkCode(r.Context(), u, in.Code); err != nil {
			failCode(w, err)
			return
		}
		if err := s.DropTwo(r.Context(), u.id); err != nil {
			unavailable(w, err)
			return
		}
		s.rec.Record(events.Warn, "Accounts", u.name+" turned off two-factor authentication")
	}
	httpx.JSON(w, struct{}{})
}

func failCode(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errCode):
		httpx.Fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errCoding):
		httpx.Fail(w, http.StatusTooManyRequests, err.Error())
	default:
		unavailable(w, err)
	}
}

// password changes one's own password. A member who can only access shares can't log into the web page and changes it with the old password; an admin must log in first.
func (s *Service) password(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Password, Next string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil || len(in.Password) > maxLength {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := CheckPassword(in.Next); err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	name, err := s.who(r)
	if err != nil {
		unavailable(w, err)
		return
	}
	s.hashing.Lock()
	u, ok := s.check(w, r, in.Name, in.Password, "Current password is incorrect")
	s.hashing.Unlock()
	if !ok {
		return
	}
	if !u.on || u.role != Member && !strings.EqualFold(u.name, name) {
		httpx.Fail(w, http.StatusForbidden, "Sign in first")
		return
	}
	if len(u.secret) > 0 && name == "" && !inside(r.Context(), visitor(r)) { // the password alone isn't enough when two-step verification is on
		httpx.Fail(w, http.StatusForbidden, "With two-step verification on, change the password on the local network")
		return
	}
	// change the share password first: if it fails, the web password stays unchanged, keeping both the same
	if s.OnPassword != nil {
		err = s.OnPassword(context.WithoutCancel(r.Context()), u.id, in.Next)
	}
	if err == nil {
		err = s.SetPassword(r, u.id, in.Next)
	}
	if err != nil {
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	s.rec.Record(events.OK, "Accounts", u.name+" changed their password")
	if s.PasswordChanged != nil {
		s.PasswordChanged(u.id)
	}
	httpx.JSON(w, struct{}{})
}

// near means connecting from a home network address. Tailscale peers are not trusted by address:
// 100.64.0.0/10 is also carrier-grade NAT, shared with strangers; see inside.
func near(ip string) bool {
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	a, err := netip.ParseAddr(ip)
	a = a.Unmap()
	return err == nil && (a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast())
}

type tailnetKey struct{}

// FromTailnet marks a request that came through the built-in Tailscale tunnel; its peers count as the home network.
func FromTailnet(ctx context.Context) context.Context {
	return context.WithValue(ctx, tailnetKey{}, true)
}

// inside means the home network, or the built-in Tailscale tunnel.
func inside(ctx context.Context, ip string) bool {
	t, _ := ctx.Value(tailnetKey{}).(bool)
	return t || near(ip)
}

// bucket groups addresses when counting wrong attempts: an IPv6 /64 usually belongs to one household, or one attacker.
func bucket(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}

func (s *Store) setTwo(ctx context.Context, id int64, secret, recovery []byte, step int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET totp = $2, recovery = $3, totp_step = $4 WHERE id = $1`, id, secret, recovery, step)
	return err
}

func (s *Store) usedStep(ctx context.Context, id, step int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET totp_step = $2 WHERE id = $1`, id, step)
	return err
}
