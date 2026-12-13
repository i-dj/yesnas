package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/i18n"
)

const timeout = 20 * time.Second

var client = &http.Client{Timeout: timeout}

type sender func(ctx context.Context, m Message) error

// channelKey is how each channel is named in Config.Off.
var channelKey = map[string]string{"Push service": "push", "Email": "mail", "Webhook": "webhook"}

// channels lists the enabled channels; the names are also the names shown on the web page.
func channels(c Config) map[string]sender {
	out := map[string]sender{}
	if c.Push.Enabled {
		out["Push service"] = c.Push.send
	}
	if c.Mail.Enabled {
		out["Email"] = c.Mail.send
	}
	if c.Webhook.Enabled {
		out["Webhook"] = c.Webhook.send
	}
	return out
}

const wecomPrefix = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key="

var (
	token    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	sc3      = regexp.MustCompile(`^sctp(\d+)t`)
	telegram = regexp.MustCompile(`^(\d+:[A-Za-z0-9_-]+)/(-?\d+|@\w+)$`)
	hostname = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)
)

func web(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// check checks only the enabled channels.
func (c Config) check() error {
	if p := c.Push; p.Enabled {
		ok := false
		switch p.Kind {
		case "bark":
			ok = token.MatchString(p.Key) || web(p.Key)
		case "serverchan":
			ok = token.MatchString(p.Key)
		case "wecom":
			ok = strings.HasPrefix(p.Key, wecomPrefix)
		case "telegram":
			ok = telegram.MatchString(p.Key)
		}
		if !ok {
			return errors.New("The push service key has an invalid format")
		}
	}
	if m := c.Mail; m.Enabled {
		_, err1 := mail.ParseAddress(m.sender())
		_, err2 := mail.ParseAddress(m.recipient())
		switch {
		case !hostname.MatchString(m.Host) || m.Port < 1 || m.Port > 65535:
			return errors.New("Invalid mail server address or port")
		case !slices.Contains([]string{"ssl", "starttls", "none"}, m.Security):
			return errors.New("Invalid mail encryption method")
		case m.User == "" || m.Pass == "":
			return errors.New("Enter the email account and password")
		case err1 != nil:
			return errors.New("Invalid sender email")
		case err2 != nil:
			return errors.New("Invalid recipient email")
		}
	}
	if c.Webhook.Enabled && !web(c.Webhook.URL) {
		return errors.New("Invalid webhook URL")
	}
	return nil
}

func host() string {
	name, _ := os.Hostname()
	return name
}

// full is the body of a push: the content, plus how to handle it
func (m Message) full() string {
	if m.Hint == "" {
		return m.Body
	}
	return m.Body + "\n" + m.Hint
}

func (p Push) send(ctx context.Context, m Message) error {
	title := Brand + " · " + m.Title
	m.Body = m.full()
	switch p.Kind {
	case "bark":
		body := map[string]string{"title": title, "body": m.Body, "group": "NAS"}
		if m.Urgent {
			body["level"] = "timeSensitive"
		}
		if web(p.Key) { // self-hosted Bark server
			return post(ctx, p.Key, body)
		}
		body["device_key"] = p.Key
		return post(ctx, "https://api.day.app/push", body)
	case "serverchan":
		to := "https://sctapi.ftqq.com/" + p.Key + ".send"
		if id := sc3.FindStringSubmatch(p.Key); id != nil {
			to = "https://" + id[1] + ".push.ft07.com/send/" + p.Key + ".send"
		}
		return post(ctx, to, map[string]string{"title": title, "desp": m.Body})
	case "wecom":
		return post(ctx, p.Key, map[string]any{"msgtype": "text", "text": map[string]string{"content": title + "\n" + m.Body}})
	case "telegram":
		id := telegram.FindStringSubmatch(p.Key)
		if id == nil {
			return errors.New("The key has an invalid format")
		}
		return post(ctx, "https://api.telegram.org/bot"+id[1]+"/sendMessage", map[string]string{"chat_id": id[2], "text": title + "\n" + m.Body})
	}
	return errors.New("This push service isn't supported")
}

func (h Webhook) send(ctx context.Context, m Message) error {
	return post(ctx, h.URL, map[string]any{"device": host(), "title": m.Title, "message": m.full(), "urgent": m.Urgent, "time": m.T})
}

// post sends JSON. Push services often return 200 even on error, so the content must be checked too.
func post(ctx context.Context, to string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to, bytes.NewReader(b))
	if err != nil {
		return errors.New("Invalid address")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	res, err := client.Do(req)
	if err != nil {
		return reason(err)
	}
	defer res.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	return verdict(res.StatusCode, text)
}

// reason removes the URL: it contains a key.
func reason(err error) error {
	var u *url.Error
	var n net.Error
	switch {
	case errors.As(err, &n) && n.Timeout():
		return errors.New("The connection timed out")
	case errors.As(err, &u):
		return fmt.Errorf("Couldn't connect (%w)", u.Err)
	}
	return err
}

func verdict(status int, text []byte) error {
	var r struct {
		Code        *int   `json:"code"`
		Errcode     *int   `json:"errcode"`
		OK          *bool  `json:"ok"`
		Message     string `json:"message"`
		Errmsg      string `json:"errmsg"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(text, &r)
	if status/100 == 2 && (r.Code == nil || *r.Code == 0 || *r.Code == 200) && (r.Errcode == nil || *r.Errcode == 0) && (r.OK == nil || *r.OK) {
		return nil
	}
	if why := r.Message + r.Errmsg + r.Description; why != "" {
		return errors.New("Rejected: " + why)
	}
	return fmt.Errorf("The server returned error %d", status)
}

/* —— email —— */

func (m Mail) sender() string {
	if m.From != "" {
		return m.From
	}
	return m.User
}

// recipient is the recipient of notifications; if not given, it goes to the sender mailbox itself.
func (m Mail) recipient() string {
	if m.To != "" {
		return m.To
	}
	return m.sender()
}

func (m Mail) send(ctx context.Context, msg Message) error {
	from, err := m.from()
	if err != nil {
		return err
	}
	to, err := mail.ParseAddress(m.recipient())
	if err != nil {
		return errors.New("Invalid recipient email")
	}
	list := []*mail.Address{to}
	p := msg.page()
	return m.deliver(ctx, from, list, build(from, list, Brand+" · "+msg.Title, p.html(), p.text(), map[string][]byte{"logo": logo}, nil), timeout)
}

// deliver hands the written email to the mail server; most is the longest time.
func (m Mail) deliver(ctx context.Context, from *mail.Address, to []*mail.Address, body []byte, most time.Duration) error {
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", net.JoinHostPort(m.Host, strconv.Itoa(m.Port)))
	if err != nil {
		return errors.New("Couldn't connect to the mail server")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(most))
	conf := &tls.Config{ServerName: m.Host}
	if m.Security == "ssl" {
		conn = tls.Client(conn, conf)
	}
	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		return fmt.Errorf("The mail server didn't respond properly. Check the port and encryption method (%w).", err)
	}
	if m.Security == "starttls" {
		if err := c.StartTLS(conf); err != nil {
			return fmt.Errorf("Couldn't encrypt the connection (%w)", err)
		}
	}
	if err := c.Auth(&mailAuth{user: m.User, pass: m.Pass}); err != nil {
		return fmt.Errorf("Wrong account or password (%w)", err)
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit()
	return nil
}

// page is the content of the notification email: the title is what happened, and below it are how to handle it and the time.
func (m Message) page() page {
	lines := strings.Split(m.Body, "\n")
	p := page{Title: lines[0], Lines: lines[1:], Hint: m.Hint, Tone: m.Tone}
	if len([]rune(p.Title)) > 40 { // if too long, put it in the body and write the category as the title
		p.Title, p.Lines = m.Title, lines
	}
	p.Lang = m.lang
	p.Rows = [][2]string{{i18n.T(m.lang, "Category"), m.Title}, {i18n.T(m.lang, "Time"), time.UnixMilli(m.T).In(now().Location()).Format("2006-01-02 15:04")}}
	if l := link(); l != "" {
		p.Button, p.Link = i18n.F(m.lang, "Open %s", Brand), l
	}
	return p
}

// mailAuth supports PLAIN and LOGIN (Outlook has only the latter); whether to encrypt is decided by the settings.
type mailAuth struct{ user, pass string }

func (a *mailAuth) Start(s *smtp.ServerInfo) (string, []byte, error) {
	if slices.Contains(s.Auth, "PLAIN") || !slices.Contains(s.Auth, "LOGIN") {
		return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
	}
	return "LOGIN", nil, nil
}

func (a *mailAuth) Next(ask []byte, more bool) ([]byte, error) {
	switch {
	case !more:
		return nil, nil
	case strings.HasPrefix(strings.ToLower(string(ask)), "user"):
		return []byte(a.user), nil
	}
	return []byte(a.pass), nil
}
