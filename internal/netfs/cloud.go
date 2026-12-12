package netfs

// Cloud drives connect through rclone; the login is done on the cloud drive's own web page, and YesNAS saves only the token it gives.
//
// After login, the cloud drive redirects to localhost, which is the user's own computer, not the NAS, so it fails to open;
// have the user paste that URL back, and hand it to the rclone waiting on the NAS.

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var clouds = []string{"drive", "onedrive", "dropbox"}

func (x *saved) cloud() bool { return slices.Contains(clouds, x.Kind) }

// login is the cloud drive's login information, stored as JSON in saved.Key.
type login struct {
	Token json.RawMessage `json:"token"`
	Drive string          `json:"drive,omitempty"` // OneDrive needs to say which drive
	Type  string          `json:"type,omitempty"`
}

var drivePattern = regexp.MustCompile(`^[A-Za-z0-9!._-]{0,200}$`)

func readLogin(key string) (l login, err error) {
	var t struct {
		Access string `json:"access_token"`
	}
	if key == "" {
		return l, errors.New("Sign in to the cloud drive first")
	}
	if len(key) > 32<<10 || json.Unmarshal([]byte(key), &l) != nil || json.Unmarshal(l.Token, &t) != nil || t.Access == "" || !drivePattern.MatchString(l.Drive) || !drivePattern.MatchString(l.Type) {
		return l, errors.New("The sign-in information is invalid. Sign in again.")
	}
	var b bytes.Buffer // only one line is allowed in the config
	err = json.Compact(&b, l.Token)
	l.Token = b.Bytes()
	return l, err
}

var tokenLine = regexp.MustCompile(`(?m)^token = (\{.*\})$`)

// newest returns the newer token: rclone renews it by itself and writes it in the config file.
func newest(l login, conf string) login {
	m := tokenLine.FindStringSubmatch(conf)
	if m == nil {
		return l
	}
	var a, b struct{ Expiry time.Time }
	if json.Unmarshal(l.Token, &a) == nil && json.Unmarshal([]byte(m[1]), &b) == nil && b.Expiry.After(a.Expiry) {
		l.Token = json.RawMessage(m[1])
	}
	return l
}

func (x *saved) cloudConfig() (string, error) {
	l, err := readLogin(x.Key)
	if err != nil {
		return "", err
	}
	if b, err := os.ReadFile(x.conf()); err == nil && x.ID != "" {
		l = newest(l, string(b))
	}
	text := "[r]\ntype = " + x.Kind + "\ntoken = " + string(l.Token) + "\n"
	switch x.Kind {
	case "drive":
		text += "scope = drive\n"
	case "onedrive":
		text += "drive_id = " + l.Drive + "\ndrive_type = " + l.Type + "\n"
	}
	return text, nil
}

var errBusy = errors.New("The cloud drive is busy. Try again in a little while.")

// A cloud drive has no password to get wrong. Old components also report rate limiting as no permission.
var busyPattern = regexp.MustCompile(`(?i)cloud drive is busy|incorrect account or password|service ?(not ?available|unavailable)`) // matches the component's error

// patient retries twice when a cloud drive rate-limits or has a temporary error: many people share the request, and it is common right after login.
func patient(ctx context.Context, wait time.Duration, ask func() error) error {
	for i := 0; ; i++ {
		err := ask()
		if err == nil || !busyPattern.MatchString(err.Error()) {
			return err
		}
		if i == 2 {
			return errBusy
		}
		select {
		case <-ctx.Done():
			return errBusy
		case <-time.After(wait << i):
		}
	}
}

/* —— login, on the web side —— */

const ticketMark = "ticket:"

// door allows only one login at a time; a finished login is kept in done, to use when mounting, and the token is not sent to the browser.
type door struct {
	mu    sync.Mutex
	kind  string
	state string
	stop  context.CancelFunc
	out   chan string
	done  map[string]string
}

// open makes rclone start waiting and returns the cloud drive's login URL.
func (d *door) open(kind string) (string, error) {
	if !slices.Contains(clouds, kind) {
		return "", errors.New("This cloud drive isn't supported")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil {
		d.stop()
		<-d.out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	cmd := exec.CommandContext(ctx, "rclone", "authorize", kind, "--auth-no-open-browser", "--config", "/dev/null")
	var text bytes.Buffer
	cmd.Stdout = &text
	log, err := cmd.StderrPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return "", errors.New("rclone isn't installed. Run the helper install command again.")
	}
	local, out := make(chan string, 1), make(chan string, 1)
	go func() {
		for s := bufio.NewScanner(log); s.Scan(); {
			if i := strings.Index(s.Text(), "http://127.0.0.1:"); i >= 0 {
				select {
				case local <- strings.TrimSpace(s.Text()[i:]):
				default:
				}
			}
		}
		_ = cmd.Wait()
		cancel()
		out <- text.String()
		close(out)
	}()
	d.kind, d.stop, d.out = kind, cancel, out
	select {
	case at := <-local:
		u, err := url.Parse(at)
		if err != nil {
			return "", err
		}
		d.state = u.Query().Get("state")
		to, _, err := visit(at)
		if err != nil || to == "" {
			return "", errors.New("Couldn't open the cloud drive's sign-in page")
		}
		return to, nil
	case <-time.After(10 * time.Second):
		cancel()
		return "", errors.New("Couldn't start signing in. Try again.")
	}
}

// visit opens a URL without following redirects.
func visit(at string) (next string, status int, err error) {
	c := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(at)
	if err != nil {
		return "", 0, err
	}
	res.Body.Close()
	return res.Header.Get("Location"), res.StatusCode, nil
}

// enter completes the login with the pasted-back URL and returns the credential's ID.
func (d *door) enter(ctx context.Context, pasted string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(pasted))
	if err != nil {
		return "", errors.New("Invalid URL")
	}
	q := u.Query()
	if q.Get("error") != "" {
		return "", errors.New("The cloud drive didn't approve the sign-in. Sign in again.")
	}
	if q.Get("code") == "" || q.Get("state") == "" {
		return "", errors.New("The URL is incomplete. Copy the URL of the page that wouldn't open after signing in. It starts with http://localhost or http://127.0.0.1.")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop == nil || q.Get("state") != d.state {
		return "", errors.New("This sign-in has expired. Sign in again.")
	}
	// take out only the two needed items; the address is always the local rclone. It exits right after receiving, and may not have time to answer, so look only at what it printed
	_, _, _ = visit("http://127.0.0.1:53682/?" + url.Values{"code": q["code"][:1], "state": q["state"][:1]}.Encode())
	text := ""
	select {
	case text = <-d.out:
	case <-time.After(30 * time.Second):
		d.stop()
		<-d.out
	}
	d.stop, d.state = nil, ""
	token := between(text)
	if token == "" {
		return "", errors.New("The cloud drive didn't return sign-in information. Sign in again.")
	}
	l := login{Token: json.RawMessage(token)}
	if d.kind == "onedrive" {
		if err = patient(ctx, time.Second, func() (err error) {
			l.Drive, l.Type, err = oneDrive(ctx, token)
			return err
		}); err != nil {
			return "", err
		}
	}
	b, err := json.Marshal(l)
	if err != nil {
		return "", errors.New("The sign-in information is invalid. Sign in again.")
	}
	if _, err := readLogin(string(b)); err != nil {
		return "", err
	}
	ticket := ticketMark + rand.Text()
	d.done = map[string]string{ticket: string(b)}
	return ticket, nil
}

// between takes out the token that rclone printed, which sits between two lines of prompts.
func between(text string) string {
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "{") && json.Valid([]byte(l)) {
			return l
		}
	}
	return ""
}

func (d *door) redeem(ticket string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if key := d.done[ticket]; key != "" {
		return key, nil
	}
	return "", errors.New("Your sign-in has expired. Sign in to the cloud drive again.")
}

// oneDrive asks Microsoft which drive this account's is.
func oneDrive(ctx context.Context, token string) (id, kind string, err error) {
	var t struct {
		Access string `json:"access_token"`
	}
	if err := json.Unmarshal([]byte(token), &t); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://graph.microsoft.com/v1.0/me/drive?$select=id,driveType", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+t.Access)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", errors.New("Can't connect to OneDrive")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
		return "", "", errBusy
	}
	var out struct{ ID, DriveType string }
	if json.NewDecoder(res.Body).Decode(&out) != nil || out.ID == "" {
		return "", "", errors.New("This Microsoft account doesn't have OneDrive available")
	}
	return out.ID, cmp.Or(out.DriveType, "personal"), nil
}
