package advisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"yesnas/internal/i18n"
)

// Config says which AI to use. claude uses Anthropic's API, the others use OpenAI-compatible APIs, including Ollama on the LAN.
type Config struct {
	Kind   string `json:"kind"` // claude, openai; empty means not connected
	URL    string `json:"url"`
	Key    string `json:"key"`
	Saved  bool   `json:"saved"` // only for responses: a key already exists
	Model  string `json:"model"`
	Weekly bool   `json:"weekly"`
	Lang   string `json:"lang,omitempty"` // language the AI writes in: the language the last person to save the settings uses on the web page
}

const (
	claudeVersion = "2026-10-21"
	claudeBest    = "claude-opus-5-5"
	maxReply      = 4 << 20
)

var claudeURL = "https://api.anthropic.com/v1"

// don't follow redirects, so the key is not carried elsewhere
var client = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c Config) base() string {
	if c.Kind == "claude" {
		return claudeURL
	}
	return strings.TrimRight(c.URL, "/")
}

func (c Config) check() error {
	if c.Kind == "claude" {
		if c.Key == "" {
			return errors.New("Enter the key")
		}
		return nil
	}
	u, err := url.Parse(c.URL)
	if c.Kind != "openai" || err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("Invalid AI service URL")
	}
	if u.Scheme == "http" && !local(u.Hostname()) {
		return errors.New("Addresses outside the local network must use https")
	}
	return nil
}

func local(host string) bool {
	if a, err := netip.ParseAddr(host); err == nil {
		return a.IsPrivate() || a.IsLoopback()
	}
	return host == "localhost" || strings.HasSuffix(host, ".local") || !strings.Contains(host, ".")
}

func (c Config) call(ctx context.Context, method, path string, in, out any, beta string) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base()+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Kind == "claude" {
		req.Header.Set("x-api-key", c.Key)
		req.Header.Set("anthropic-version", claudeVersion)
		if beta != "" {
			req.Header.Set("anthropic-beta", beta)
		}
	} else if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	res, err := client.Do(req)
	if err != nil {
		var t net.Error
		if errors.As(err, &t) && t.Timeout() {
			return errors.New("The AI service took too long to respond")
		}
		return errors.New("Couldn't connect to the AI service")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return errors.New("The AI service's response was cut off")
	}
	if res.StatusCode != http.StatusOK {
		return refused(res.StatusCode, b)
	}
	if json.Unmarshal(b, out) != nil {
		return errors.New("This address isn't an AI service")
	}
	return nil
}

// rejected is when the service does not accept the request; Status is the status it returned.
type rejected struct {
	error
	Status int
}

func refused(status int, b []byte) error { return rejected{describe(status, b), status} }

func rejectedWith(err error, status int) bool {
	var r rejected
	return errors.As(err, &r) && r.Status == status
}

func describe(status int, b []byte) error {
	switch {
	case status == http.StatusUnauthorized:
		return errors.New("Wrong key")
	case status == http.StatusPaymentRequired:
		return errors.New("The AI account is out of credit")
	case status == http.StatusTooManyRequests:
		return errors.New("The AI account has hit its limit, or requests are too frequent")
	case status >= 500:
		return errors.New("The AI service is temporarily unavailable")
	}
	var e struct{ Error struct{ Message string } }
	_ = json.Unmarshal(bytes.Trim(b, "[] \r\n"), &e) // Gemini sometimes wraps it in an array
	if strings.Contains(strings.ToLower(e.Error.Message), "valid api key") || strings.Contains(e.Error.Message, "API key not valid") {
		return errors.New("Wrong key")
	}
	if m := []rune(e.Error.Message); len(m) > 0 {
		return fmt.Errorf("The AI service rejected the request: %s", string(m[:min(len(m), 200)]))
	}
	return fmt.Errorf("The AI service rejected the request (%d)", status)
}

// waits is how long to wait before retrying when too busy; free services often do this.
var waits = []time.Duration{20 * time.Second, time.Minute}

func (c Config) post(ctx context.Context, path string, in, out any, beta string) error {
	for _, wait := range waits {
		if err := c.call(ctx, http.MethodPost, path, in, out, beta); !rejectedWith(err, http.StatusTooManyRequests) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	return c.call(ctx, http.MethodPost, path, in, out, beta)
}

// models lists the models the account can use and also validates the key; it costs nothing.
func (c Config) models(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	path := "/models"
	if c.Kind == "claude" {
		path += "?limit=1000"
	}
	var r struct{ Data []struct{ ID string } }
	if err := c.call(ctx, http.MethodGet, path, nil, &r, ""); rejectedWith(err, http.StatusNotFound) && c.Model != "" {
		return []string{c.Model}, nil // service without a model list
	} else if err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range r.Data {
		out = append(out, m.ID)
	}
	if len(out) == 0 {
		return nil, errors.New("This AI service has no available models")
	}
	if i := slices.Index(out, claudeBest); i > 0 { // pick the first by default
		out = slices.Insert(slices.Delete(out, i, i+1), 0, claudeBest)
	}
	return out, nil
}

// ask has the AI answer according to schema, reading the result into out. If the format is wrong, ask once more.
func (c Config) ask(ctx context.Context, system string, facts any, schema map[string]any, out interface{ ok() bool }) error {
	b, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	if c.Lang == i18n.Zh {
		system = strings.Replace(system, "Write in English", "Write in Simplified Chinese", 1)
	}
	for range 2 {
		var text string
		if c.Kind == "claude" {
			text, err = c.claude(ctx, system, string(b), schema)
		} else {
			text, err = c.openai(ctx, system, string(b), schema)
		}
		if err != nil {
			return err
		}
		from, to := strings.Index(text, "{"), strings.LastIndex(text, "}")
		if from >= 0 && to > from && json.Unmarshal([]byte(text[from:to+1]), out) == nil && out.ok() {
			return nil
		}
	}
	return errors.New("The AI's answer was in the wrong format. Try a different model.")
}

func (c Config) claude(ctx context.Context, system, user string, schema map[string]any) (string, error) {
	in := map[string]any{
		"model": c.Model, "max_tokens": 16000, "system": system,
		"messages":      []any{map[string]any{"role": "user", "content": user}},
		"output_config": map[string]any{"format": map[string]any{"type": "json_schema", "schema": schema}},
	}
	beta := ""
	// when wrongly rejected, the server retries with another model; only these models support it
	if slices.ContainsFunc([]string{"claude-opus-5", "claude-sonnet-5-5", "claude-fable-5-"}, func(p string) bool { return strings.HasPrefix(c.Model, p) }) {
		in["fallbacks"], beta = "default", "server-side-fallback-2026-07-01"
	}
	var r struct {
		StopReason string `json:"stop_reason"`
		Content    []struct{ Type, Text string }
	}
	if err := c.post(ctx, "/messages", in, &r, beta); err != nil {
		return "", err
	}
	switch r.StopReason {
	case "refusal":
		return "", errors.New("The AI declined this analysis")
	case "max_tokens":
		return "", errors.New("The AI's answer was too long and got cut off")
	}
	var text strings.Builder
	for _, b := range r.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	return text.String(), nil
}

func (c Config) openai(ctx context.Context, system, user string, schema map[string]any) (string, error) {
	b, err := json.Marshal(schema)
	if err != nil {
		return "", err
	}
	in := map[string]any{
		"model": c.Model, "response_format": map[string]any{"type": "json_object"},
		"messages": []any{
			map[string]any{"role": "system", "content": system + "\n\nOutput only one JSON object that matches this JSON Schema: " + string(b)},
			map[string]any{"role": "user", "content": user},
		},
	}
	var r struct {
		Choices []struct{ Message struct{ Content string } }
	}
	err = c.post(ctx, "/chat/completions", in, &r, "")
	if rejectedWith(err, http.StatusBadRequest) { // some models don't support a specified format, as the prompt also says
		delete(in, "response_format")
		err = c.post(ctx, "/chat/completions", in, &r, "")
	}
	if err != nil {
		return "", err
	}
	if len(r.Choices) == 0 {
		return "", errors.New("The AI didn't answer")
	}
	// some models also write out their thinking
	text := r.Choices[0].Message.Content
	if _, after, ok := strings.Cut(text, "</think>"); ok {
		text = after
	}
	return text, nil
}
