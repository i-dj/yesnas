package remote

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The API addresses of each provider, replaced in tests.
var (
	cloudflareAPI = "https://api.cloudflare.com/client/v4"
	aliyunAPI     = "https://alidns.aliyuncs.com/"
	dnspodAPI     = "https://dnsapi.cn/"
	duckdnsAPI    = "https://www.duckdns.org/update"
)

type zone struct{ id, name string }

type record struct{ id, value string }

// provider is a service provider that can manage DNS records.
type provider interface {
	zone(ctx context.Context, name string) (zone, bool, error)
	list(ctx context.Context, z zone, name, kind string) ([]record, error)
	save(ctx context.Context, z zone, id, name, kind, value string) error // when id is empty, add a new one
	remove(ctx context.Context, z zone, id string) error
}

func newProvider(kind, key string) (provider, error) {
	a, b, pair := strings.Cut(strings.TrimSpace(key), ",")
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch kind {
	case "cloudflare":
		return cloudflare{a}, nil
	case "aliyun", "dnspod":
		if !pair || a == "" || b == "" {
			return nil, errors.New("Enter both parts of the key, separated by a comma")
		}
		if kind == "aliyun" {
			return aliyun{a, b}, nil
		}
		return dnspod{a + "," + b}, nil
	}
	return nil, errors.New("This provider isn't supported")
}

// setRecord makes the DNS of name become value.
func setRecord(ctx context.Context, kind, key, name, typ, value string) error {
	if kind == "duckdns" {
		q := url.Values{"domains": {duckName(name)}, "token": {strings.TrimSpace(key)}}
		if typ == "TXT" {
			q.Set("txt", value)
		} else {
			q.Set("ip", value)
		}
		return duckdns(ctx, q)
	}
	p, z, err := locate(ctx, kind, key, name)
	if err != nil {
		return err
	}
	old, err := p.list(ctx, z, name, typ)
	if err != nil {
		return err
	}
	for _, r := range old {
		if r.value == value {
			return nil
		}
	}
	id := ""
	if len(old) > 0 {
		id = old[0].id
	}
	return p.save(ctx, z, id, name, typ, value)
}

// dropRecord deletes the one whose value is value.
func dropRecord(ctx context.Context, kind, key, name, typ, value string) error {
	if kind == "duckdns" {
		return duckdns(ctx, url.Values{"domains": {duckName(name)}, "token": {strings.TrimSpace(key)}, "txt": {value}, "clear": {"true"}})
	}
	p, z, err := locate(ctx, kind, key, name)
	if err != nil {
		return err
	}
	old, err := p.list(ctx, z, name, typ)
	for _, r := range old {
		if r.value == value {
			err = errors.Join(err, p.remove(ctx, z, r.id))
		}
	}
	return err
}

// locate tries from long to short, to find which domain in the account name belongs to.
func locate(ctx context.Context, kind, key, name string) (provider, zone, error) {
	p, err := newProvider(kind, key)
	if err != nil {
		return nil, zone{}, err
	}
	for at := name; strings.Contains(at, "."); _, at, _ = strings.Cut(at, ".") {
		if z, ok, err := p.zone(ctx, at); ok || err != nil {
			return p, z, err
		}
	}
	return nil, zone{}, errors.New("No domain managed by this key contains " + strings.TrimPrefix(name, challenge))
}

// sub is the part of name inside z; @ for the domain itself.
func (z zone) sub(name string) string {
	return cmp.Or(strings.TrimSuffix(strings.TrimSuffix(name, z.name), "."), "@")
}

func call(req *http.Request, out any) (int, error) {
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	req.Header.Set("User-Agent", "YesNAS/1.0")
	res, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		return 0, errors.New("Couldn't connect to the provider") // the original error contains an address with the key
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, errors.New("Connection lost")
	}
	if s, ok := out.(*string); ok {
		*s = string(b)
		return res.StatusCode, nil
	}
	if json.Unmarshal(b, out) != nil {
		return res.StatusCode, errors.New("The provider returned an unexpected response")
	}
	return res.StatusCode, nil
}

/* —— DuckDNS —— */

// duckName takes the xxx out of xxx.duckdns.org; deeper names are also managed by it.
func duckName(name string) string {
	s := strings.TrimSuffix(name, ".duckdns.org")
	return s[strings.LastIndex(s, ".")+1:]
}

func duckdns(ctx context.Context, q url.Values) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, duckdnsAPI+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	var s string
	if _, err := call(req, &s); err != nil {
		return err
	}
	if !strings.HasPrefix(s, "OK") {
		return errors.New("DuckDNS didn't accept it. Check the domain and token.")
	}
	return nil
}

/* —— Cloudflare —— */

type cloudflare struct{ token string }

func (c cloudflare) do(ctx context.Context, method, path string, body, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, method, cloudflareAPI+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	var r struct {
		Success bool
		Errors  []struct{ Message string }
		Result  json.RawMessage
	}
	code, err := call(req, &r)
	switch {
	case code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusBadRequest && path[:7] == "/zones?":
		return errors.New("The API token is wrong or isn't allowed to change DNS")
	case err != nil:
		return err
	case !r.Success && len(r.Errors) > 0:
		return errors.New("Cloudflare: " + r.Errors[0].Message)
	case !r.Success:
		return errors.New("Cloudflare didn't accept it")
	case out == nil:
		return nil
	}
	return json.Unmarshal(r.Result, out)
}

func (c cloudflare) zone(ctx context.Context, name string) (zone, bool, error) {
	var l []struct{ ID, Name string }
	if err := c.do(ctx, http.MethodGet, "/zones?name="+url.QueryEscape(name), nil, &l); err != nil || len(l) == 0 {
		return zone{}, false, err
	}
	return zone{l[0].ID, l[0].Name}, true, nil
}

func (c cloudflare) list(ctx context.Context, z zone, name, kind string) (out []record, err error) {
	var l []struct{ ID, Content string }
	err = c.do(ctx, http.MethodGet, "/zones/"+z.id+"/dns_records?"+url.Values{"type": {kind}, "name": {name}}.Encode(), nil, &l)
	for _, r := range l {
		out = append(out, record{r.ID, strings.Trim(r.Content, `"`)})
	}
	return out, err
}

func (c cloudflare) save(ctx context.Context, z zone, id, name, kind, value string) error {
	if id != "" { // only change the content, keeping the original proxy setting
		return c.do(ctx, http.MethodPatch, "/zones/"+z.id+"/dns_records/"+id, map[string]any{"content": value}, nil)
	}
	return c.do(ctx, http.MethodPost, "/zones/"+z.id+"/dns_records", map[string]any{"type": kind, "name": name, "content": value, "ttl": 60}, nil)
}

func (c cloudflare) remove(ctx context.Context, z zone, id string) error {
	return c.do(ctx, http.MethodDelete, "/zones/"+z.id+"/dns_records/"+id, nil, nil)
}

/* —— Alibaba Cloud —— */

type aliyun struct{ id, secret string }

func (a aliyun) do(ctx context.Context, action string, q url.Values, out any) (string, error) {
	for k, v := range map[string]string{"Action": action, "Format": "JSON", "Version": "2015-01-09", "AccessKeyId": a.id, "SignatureMethod": "HMAC-SHA1", "SignatureVersion": "1.0", "SignatureNonce": rand.Text(), "Timestamp": time.Now().UTC().Format("2006-01-02T15:04:05Z")} {
		q.Set(k, v)
	}
	q.Set("Signature", a.sign(q))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, aliyunAPI+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	var raw string
	if _, err := call(req, &raw); err != nil {
		return "", err
	}
	var r struct{ Code, Message string }
	if json.Unmarshal([]byte(raw), &r) != nil {
		return "", errors.New("The provider returned an unexpected response")
	}
	switch {
	case strings.HasPrefix(r.Code, "InvalidAccessKeyId"), r.Code == "SignatureDoesNotMatch", strings.HasPrefix(r.Code, "Forbidden"):
		return r.Code, errors.New("The AccessKey is wrong or isn't allowed to change DNS")
	case r.Code != "":
		return r.Code, errors.New("Alibaba Cloud: " + r.Message)
	case out == nil:
		return "", nil
	}
	return "", json.Unmarshal([]byte(raw), out)
}

func (a aliyun) sign(q url.Values) string {
	enc := strings.NewReplacer("+", "%20", "*", "%2A", "%7E", "~")
	text := "GET&%2F&" + enc.Replace(url.QueryEscape(enc.Replace(q.Encode())))
	m := hmac.New(sha1.New, []byte(a.secret+"&"))
	m.Write([]byte(text))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func (a aliyun) zone(ctx context.Context, name string) (zone, bool, error) {
	code, err := a.do(ctx, "DescribeDomainInfo", url.Values{"DomainName": {name}}, nil)
	if strings.HasPrefix(code, "InvalidDomainName") || strings.HasPrefix(code, "IncorrectDomainUser") {
		return zone{}, false, nil
	}
	return zone{name, name}, err == nil, err
}

func (a aliyun) list(ctx context.Context, z zone, name, kind string) (out []record, err error) {
	var r struct {
		DomainRecords struct {
			Record []struct{ RecordID, Value string }
		}
	}
	_, err = a.do(ctx, "DescribeSubDomainRecords", url.Values{"SubDomain": {z.sub(name) + "." + z.name}, "DomainName": {z.name}, "Type": {kind}}, &r)
	for _, x := range r.DomainRecords.Record {
		out = append(out, record{x.RecordID, x.Value})
	}
	return out, err
}

func (a aliyun) save(ctx context.Context, z zone, id, name, kind, value string) error {
	q, action := url.Values{"RR": {z.sub(name)}, "Type": {kind}, "Value": {value}}, "UpdateDomainRecord"
	if id == "" {
		action = "AddDomainRecord"
		q.Set("DomainName", z.name)
	} else {
		q.Set("RecordId", id)
	}
	_, err := a.do(ctx, action, q, nil)
	return err
}

func (a aliyun) remove(ctx context.Context, _ zone, id string) error {
	_, err := a.do(ctx, "DeleteDomainRecord", url.Values{"RecordId": {id}}, nil)
	return err
}

/* —— Tencent Cloud DNSPod —— */

type dnspod struct{ token string }

func (d dnspod) do(ctx context.Context, action string, q url.Values, out any) (string, error) {
	q.Set("login_token", d.token)
	q.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, dnspodAPI+action, strings.NewReader(q.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var raw string
	if _, err := call(req, &raw); err != nil {
		return "", err
	}
	var r struct {
		Status struct{ Code, Message string }
	}
	if json.Unmarshal([]byte(raw), &r) != nil {
		return "", errors.New("The provider returned an unexpected response")
	}
	switch r.Status.Code {
	case "1":
	case "-1", "10000", "10001", "10002", "10003", "10004":
		return r.Status.Code, errors.New("The DNSPod token is wrong")
	default:
		return r.Status.Code, errors.New("DNSPod: " + r.Status.Message)
	}
	if out == nil {
		return "1", nil
	}
	return "1", json.Unmarshal([]byte(raw), out)
}

func (d dnspod) zone(ctx context.Context, name string) (zone, bool, error) {
	code, err := d.do(ctx, "Domain.Info", url.Values{"domain": {name}}, nil)
	if code == "6" || code == "7" || code == "8" || code == "13" { // the domain is invalid, not one's own, or has no record
		return zone{}, false, nil
	}
	return zone{name, name}, err == nil, err
}

func (d dnspod) list(ctx context.Context, z zone, name, kind string) (out []record, err error) {
	var r struct{ Records []struct{ ID, Value string } }
	code, err := d.do(ctx, "Record.List", url.Values{"domain": {z.name}, "sub_domain": {z.sub(name)}, "record_type": {kind}}, &r)
	if code == "10" { // no record yet
		return nil, nil
	}
	for _, x := range r.Records {
		out = append(out, record{x.ID, x.Value})
	}
	return out, err
}

func (d dnspod) save(ctx context.Context, z zone, id, name, kind, value string) error {
	q, action := url.Values{"domain": {z.name}, "sub_domain": {z.sub(name)}, "record_type": {kind}, "record_line": {"\u9ed8\u8ba4"}, "value": {value}}, "Record.Create" // record_line is DNSPod's "default" line, named in Chinese by its API
	if id != "" {
		action = "Record.Modify"
		q.Set("record_id", id)
	}
	_, err := d.do(ctx, action, q, nil)
	return err
}

func (d dnspod) remove(ctx context.Context, z zone, id string) error {
	_, err := d.do(ctx, "Record.Remove", url.Values{"domain": {z.name}, "record_id": {id}}, nil)
	return err
}
