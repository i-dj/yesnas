package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
)

// Passkeys: each user can add their own; signing in with one skips the password and the two-step code.
// A passkey only works on the domain it was made on, so it is stored with that domain.

const (
	ceremonyFor = 5 * time.Minute
	maxPending  = 1000
	maxKeys     = 20
)

// Passkey is one saved passkey, as shown on the account page.
type Passkey struct {
	ID      string `json:"id"` // base64url credential id
	Name    string `json:"name"`
	Domain  string `json:"domain"`
	Store   string `json:"store,omitempty"` // where the passkey is kept, e.g. iCloud Keychain; empty when unknown
	Created int64  `json:"created"`         // milliseconds
	Used    int64  `json:"used"`            // milliseconds; 0 means never
}

type pending struct {
	data  webauthn.SessionData
	user  int64 // 0 for sign-in
	rp    string
	until time.Time
}

type ceremonies struct {
	mu   sync.Mutex
	list map[string]pending
}

func (c *ceremonies) put(p pending) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.list {
		if now.After(v.until) {
			delete(c.list, k)
		}
	}
	if c.list == nil {
		c.list = map[string]pending{}
	}
	if len(c.list) >= maxPending {
		return "", false
	}
	k := rand.Text()
	c.list[k] = p
	return k, true
}

// take returns and forgets the ceremony; each can be finished only once.
func (c *ceremonies) take(k string) (pending, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.list[k]
	delete(c.list, k)
	return p, ok && time.Now().Before(p.until)
}

// keyUser is a user as the passkey library sees it.
type keyUser struct {
	id    int64
	name  string
	creds []webauthn.Credential
}

func handle(id int64) []byte { return binary.BigEndian.AppendUint64(nil, uint64(id)) }

func (u keyUser) WebAuthnID() []byte                         { return handle(u.id) }
func (u keyUser) WebAuthnName() string                       { return u.name }
func (u keyUser) WebAuthnDisplayName() string                { return u.name }
func (u keyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

var errNoDomain = errors.New("Passkeys only work when YesNAS is opened through its domain over HTTPS, not an IP address")

// party returns the passkey checker for the address this page was opened on.
func party(r *http.Request) (*webauthn.WebAuthn, string, error) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	local := host == "localhost"
	if host == "" || net.ParseIP(host) != nil || (!local && (r.TLS == nil || !strings.Contains(host, "."))) {
		return nil, "", errNoDomain
	}
	scheme := "https://"
	if r.TLS == nil {
		scheme = "http://"
	}
	w, err := webauthn.New(&webauthn.Config{RPID: host, RPDisplayName: "YesNAS", RPOrigins: []string{scheme + r.Host}})
	return w, host, err
}

// stores maps the maker ID a passkey reports to where it is kept.
// From the community list at github.com/passkeydeveloper/passkey-authenticator-aaguids.
var stores = map[string]string{
	"fbfc3007-154e-4ecc-8c0b-6e020557d7bd": "iCloud Keychain",
	"dd4ec289-e01d-41c9-bb89-70fa845d4bf2": "iCloud Keychain",
	"ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4": "Google Password Manager",
	"adce0002-35bc-c60a-648b-0b25f1f05503": "Chrome on Mac",
	"771b48fd-d3d4-4f74-9232-fc157ab0507a": "Edge on Mac",
	"08987058-cadc-4b81-b6e1-30de50dcbe96": "Windows Hello",
	"9ddd1817-af5a-4672-a2b9-3e3dd95000a9": "Windows Hello",
	"6028b017-b1d4-4c02-b4b3-afcdafc96bb2": "Windows Hello",
	"bada5566-a7aa-401f-bd96-45619a55120d": "1Password",
	"d548826e-79b4-db40-a3d8-11116f7e8349": "Bitwarden",
	"531126d6-e717-415c-9320-3d9aa6981239": "Dashlane",
	"b84e4048-15dc-4dd0-8640-f4f60813c8af": "NordPass",
	"0ea242b4-43c4-4a1b-8b17-dd6d0b6baec6": "Keeper",
	"53414d53-554e-4700-0000-000000000000": "Samsung Pass",
}

// storeOf says where a passkey is kept. Safari reports no maker ID; on Apple devices that is iCloud Keychain.
func storeOf(aaguid []byte, device string) string {
	if len(aaguid) == 16 {
		id := fmt.Sprintf("%x-%x-%x-%x-%x", aaguid[0:4], aaguid[4:6], aaguid[6:8], aaguid[8:10], aaguid[10:16])
		if s, ok := stores[id]; ok {
			return s
		}
		if strings.Trim(id, "0-") != "" {
			return ""
		}
	}
	switch device {
	case "Mac", "iPhone", "iPad":
		return "iCloud Keychain"
	}
	return ""
}

func keyID(b []byte) string { return protocol.URLEncodedBase64(b).String() }

// keys reads the user's passkeys for one domain, for the checker.
func (s *Store) keys(ctx context.Context, userID int64, rp string) ([]webauthn.Credential, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM passkeys WHERE user_id = $1 AND rp = $2`, userID, rp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []webauthn.Credential
	for rows.Next() {
		var raw []byte
		var c webauthn.Credential
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &c) == nil {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func (s *Store) passkeys(ctx context.Context, userID int64) ([]Passkey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, rp, created_at, used_at, data FROM passkeys WHERE user_id = $1 ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Passkey{}
	for rows.Next() {
		var id []byte
		var p Passkey
		var made time.Time
		var used sql.NullTime
		var raw []byte
		if err := rows.Scan(&id, &p.Name, &p.Domain, &made, &used, &raw); err != nil {
			return nil, err
		}
		var c webauthn.Credential
		if json.Unmarshal(raw, &c) == nil {
			p.Store = storeOf(c.Authenticator.AAGUID, p.Name)
		}
		p.ID, p.Created = keyID(id), made.UnixMilli()
		if used.Valid {
			p.Used = used.Time.UnixMilli()
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) keyCount(ctx context.Context, userID int64) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM passkeys WHERE user_id = $1`, userID).Scan(&n)
	return n, err
}

func (s *Store) addKey(ctx context.Context, userID int64, rp, name string, c *webauthn.Credential) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO passkeys (id, user_id, name, rp, data) VALUES ($1, $2, $3, $4, $5)`, c.ID, userID, name, rp, raw)
	return err
}

// usedKey saves the new sign counter and when it was used.
func (s *Store) usedKey(ctx context.Context, c *webauthn.Credential) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE passkeys SET data = $2, used_at = now() WHERE id = $1`, c.ID, raw)
	return err
}

// byID returns an empty user when not found; that is not an error.
func (s *Store) byID(ctx context.Context, id int64) (u user, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT id, name, role, enabled, perms FROM users WHERE id = $1`, id).Scan(&u.id, &u.name, &u.role, &u.on, jsonOf(&u.perm))
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return u, err
}

// DropPasskeys removes all of a user's passkeys, e.g. when a phone is lost; returns how many there were.
func (s *Service) DropPasskeys(ctx context.Context, id int64) (int, error) {
	res, err := s.store.db.ExecContext(ctx, `DELETE FROM passkeys WHERE user_id = $1`, id)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// PasskeyCount is how many passkeys a user has, for the user list.
func (s *Service) PasskeyCount(ctx context.Context, id int64) int {
	n, _ := s.store.keyCount(ctx, id)
	return n
}

func (s *Service) passkeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+prefix+"/passkeys", s.listKeys)
	mux.HandleFunc("POST "+prefix+"/passkeys/add", s.addBegin)
	mux.HandleFunc("POST "+prefix+"/passkeys/add/{key}", s.addFinish)
	mux.HandleFunc("POST "+prefix+"/passkeys/remove", s.removeKey)
	mux.HandleFunc("POST "+prefix+"/passkey", s.keyBegin)
	mux.HandleFunc("POST "+prefix+"/passkey/{key}", s.keyFinish)
}

// signedIn returns the signed-in user, or replies and returns false.
func (s *Service) signedIn(w http.ResponseWriter, r *http.Request) (session, bool) {
	got, err := s.session(r)
	if err != nil {
		unavailable(w, err)
		return got, false
	}
	if got.name == "" {
		httpx.Fail(w, http.StatusUnauthorized, "Sign in first")
		return got, false
	}
	return got, true
}

func (s *Service) listKeys(w http.ResponseWriter, r *http.Request) {
	got, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	list, err := s.store.passkeys(r.Context(), got.id)
	if err != nil {
		unavailable(w, err)
		return
	}
	_, rp, err := party(r)
	here := ""
	if err == nil {
		here = rp
	}
	httpx.JSON(w, map[string]any{"list": list, "domain": here})
}

func (s *Service) addBegin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil || len(in.Password) > maxLength {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	got, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	s.hashing.Lock()
	_, ok = s.me(w, r, in.Password) // a borrowed session alone can't add a passkey
	s.hashing.Unlock()
	if !ok {
		return
	}
	wa, rp, err := party(r)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if n, err := s.store.keyCount(r.Context(), got.id); err != nil || n >= maxKeys {
		httpx.Fail(w, http.StatusBadRequest, "You can have up to 20 passkeys. Remove one first")
		return
	}
	creds, err := s.store.keys(r.Context(), got.id, rp)
	if err != nil {
		unavailable(w, err)
		return
	}
	u := keyUser{id: got.id, name: got.name, creds: creds}
	opts, data, err := wa.BeginRegistration(u,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: protocol.ResidentKeyRequired(), UserVerification: protocol.VerificationRequired}),
		webauthn.WithExclusions(webauthn.Credentials(creds).CredentialDescriptors()),
	)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	k, ok := s.ceremony.put(pending{data: *data, user: got.id, rp: rp, until: time.Now().Add(ceremonyFor)})
	if !ok {
		httpx.Fail(w, http.StatusTooManyRequests, "Too many requests. Try again later")
		return
	}
	httpx.JSON(w, map[string]any{"key": k, "options": opts})
}

func (s *Service) addFinish(w http.ResponseWriter, r *http.Request) {
	got, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	p, ok := s.ceremony.take(r.PathValue("key"))
	wa, rp, err := party(r)
	if !ok || err != nil || p.user != got.id || p.rp != rp {
		httpx.Fail(w, http.StatusBadRequest, "This request expired. Try again")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if utf8.RuneCountInString(name) > 40 {
		name = string([]rune(name)[:40])
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	c, err := wa.FinishRegistration(keyUser{id: got.id, name: got.name}, p.data, r)
	if err != nil {
		slog.Warn("passkey add", "err", err)
		httpx.Fail(w, http.StatusBadRequest, "Couldn't add the passkey. Try again")
		return
	}
	if err := s.store.addKey(r.Context(), got.id, rp, name, c); err != nil {
		unavailable(w, err)
		return
	}
	s.rec.Record(events.OK, "Accounts", fmt.Sprintf("Added passkey %s for %s", name, rp))
	httpx.JSON(w, map[string]string{"id": keyID(c.ID)})
}

type keyForm struct {
	ID string `json:"id"`
}

func (s *Service) keyForm(w http.ResponseWriter, r *http.Request) (session, []byte, keyForm, bool) {
	got, ok := s.signedIn(w, r)
	if !ok {
		return got, nil, keyForm{}, false
	}
	var in keyForm
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return got, nil, in, false
	}
	id, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(in.ID, "="))
	if err != nil || len(id) == 0 {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return got, nil, in, false
	}
	return got, id, in, true
}

func (s *Service) removeKey(w http.ResponseWriter, r *http.Request) {
	got, id, _, ok := s.keyForm(w, r)
	if !ok {
		return
	}
	var name string
	err := s.store.db.QueryRowContext(r.Context(), `DELETE FROM passkeys WHERE id = $1 AND user_id = $2 RETURNING name`, id, got.id).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		unavailable(w, err)
		return
	}
	if err == nil {
		s.rec.Record(events.Info, "Accounts", fmt.Sprintf("Removed passkey %s", name))
	}
	httpx.JSON(w, struct{}{})
}

// keyBegin starts signing in with a passkey; the browser offers the passkeys it has for this domain.
func (s *Service) keyBegin(w http.ResponseWriter, r *http.Request) {
	wa, rp, err := party(r)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	opts, data, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	k, ok := s.ceremony.put(pending{data: *data, rp: rp, until: time.Now().Add(ceremonyFor)})
	if !ok {
		httpx.Fail(w, http.StatusTooManyRequests, "Too many requests. Try again later")
		return
	}
	httpx.JSON(w, map[string]any{"key": k, "options": opts})
}

func (s *Service) keyFinish(w http.ResponseWriter, r *http.Request) {
	ip := bucket(visitor(r))
	s.hashing.Lock()
	f := s.fails[ip]
	locked := f.n >= maxFails && time.Now().Before(f.until) && s.guard.Load()
	s.hashing.Unlock()
	if locked {
		httpx.Fail(w, http.StatusTooManyRequests, ErrLocked.Error())
		return
	}
	p, ok := s.ceremony.take(r.PathValue("key"))
	wa, rp, err := party(r)
	if !ok || err != nil || p.user != 0 || p.rp != rp {
		httpx.Fail(w, http.StatusBadRequest, "This request expired. Try again")
		return
	}
	var who user
	find := func(_, h []byte) (webauthn.User, error) {
		if len(h) != 8 {
			return nil, errors.New("unknown user")
		}
		u, err := s.store.byID(r.Context(), int64(binary.BigEndian.Uint64(h)))
		if err != nil || u.id == 0 {
			return nil, errors.New("unknown user")
		}
		creds, err := s.store.keys(r.Context(), u.id, rp)
		if err != nil {
			return nil, err
		}
		who = u
		return keyUser{id: u.id, name: u.name, creds: creds}, nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	_, c, err := wa.FinishPasskeyLogin(find, p.data, r)
	if err != nil || who.id == 0 {
		slog.Warn("passkey sign-in", "err", err)
		s.hashing.Lock()
		if f = s.fails[ip]; time.Now().After(f.until) {
			f = failures{}
		}
		f.n, f.until = f.n+1, time.Now().Add(lockFor)
		s.fails[ip] = f
		s.hashing.Unlock()
		httpx.Fail(w, http.StatusForbidden, "This passkey isn't valid here. It may have been removed")
		return
	}
	if !who.on {
		httpx.Fail(w, http.StatusForbidden, "This account is disabled")
		return
	}
	perm := s.Effective(who.id, who.role, who.perm)
	if who.role != Admin && !perm.Web() {
		httpx.Fail(w, http.StatusForbidden, "This account can only use shared folders")
		return
	}
	if !perm.Remote && !inside(r.Context(), visitor(r)) {
		s.rec.Record(events.Warn, "Accounts", fmt.Sprintf("%s was denied sign-in from the internet (%s): this account can only sign in from the local network", who.name, visitor(r)))
		httpx.Fail(w, http.StatusForbidden, "This account can only sign in from the local network")
		return
	}
	if err := s.store.usedKey(r.Context(), c); err != nil {
		slog.Warn("save passkey use", "err", err)
	}
	if err := s.store.seen(r.Context(), who.id, ip); err != nil {
		slog.Warn("save last login", "err", err)
	}
	done := events.Acting(who.name)
	s.rec.Record(events.Info, "Accounts", fmt.Sprintf("%s signed in with a passkey from %s", who.name, ip))
	done()
	s.start(w, r, who.id, credentials{Name: who.name, Remember: r.URL.Query().Get("remember") == "1"})
}
