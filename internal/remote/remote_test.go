package remote

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/acme"
)

// A fake provider; the domain example.com holds recs: name → value.
func fakeDNS(t *testing.T) map[string]string {
	recs := map[string]string{}
	out := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux := http.NewServeMux()
	mux.HandleFunc("/cf/zones", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(403)
			out(w, map[string]any{"success": false})
			return
		}
		l := []any{}
		if r.FormValue("name") == "example.com" {
			l = append(l, map[string]string{"id": "z", "name": "example.com"})
		}
		out(w, map[string]any{"success": true, "result": l})
	})
	mux.HandleFunc("/cf/zones/z/dns_records", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var b struct{ Type, Name, Content string }
			_ = json.NewDecoder(r.Body).Decode(&b)
			recs[b.Type+" "+b.Name] = b.Content
			out(w, map[string]any{"success": true})
			return
		}
		l, k := []any{}, r.FormValue("type")+" "+r.FormValue("name")
		if v, ok := recs[k]; ok {
			l = append(l, map[string]string{"id": url.PathEscape(k), "content": v})
		}
		out(w, map[string]any{"success": true, "result": l})
	})
	mux.HandleFunc("/cf/zones/z/dns_records/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			delete(recs, r.PathValue("id"))
		} else {
			var b struct{ Content string }
			_ = json.NewDecoder(r.Body).Decode(&b)
			recs[r.PathValue("id")] = b.Content
		}
		out(w, map[string]any{"success": true})
	})
	mux.HandleFunc("/ali", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		sig := q.Get("Signature")
		q.Del("Signature")
		if sig != (aliyun{"id", "secret"}).sign(q) {
			out(w, map[string]string{"Code": "SignatureDoesNotMatch"})
			return
		}
		rr := strings.TrimPrefix(q.Get("RR")+".example.com", "@.")
		switch q.Get("Action") {
		case "DescribeDomainInfo":
			if q.Get("DomainName") != "example.com" {
				out(w, map[string]string{"Code": "InvalidDomainName.NoExist"})
				return
			}
		case "DescribeSubDomainRecords":
			l, k := []any{}, q.Get("Type")+" "+strings.TrimPrefix(q.Get("SubDomain"), "@.")
			if v, ok := recs[k]; ok {
				l = append(l, map[string]string{"RecordId": k, "Value": v})
			}
			out(w, map[string]any{"DomainRecords": map[string]any{"Record": l}})
			return
		case "AddDomainRecord", "UpdateDomainRecord":
			recs[q.Get("Type")+" "+rr] = q.Get("Value")
		case "DeleteDomainRecord":
			delete(recs, q.Get("RecordId"))
		}
		out(w, map[string]string{})
	})
	mux.HandleFunc("/pod/{action}", func(w http.ResponseWriter, r *http.Request) {
		code := "1"
		k := r.FormValue("record_type") + " " + strings.TrimPrefix(r.FormValue("sub_domain")+".example.com", "@.")
		var l []any
		switch {
		case r.FormValue("login_token") != "id,secret":
			code = "-1"
		case r.FormValue("domain") != "example.com":
			code = "6"
		case r.PathValue("action") == "Record.List":
			if v, ok := recs[k]; ok {
				l = append(l, map[string]string{"id": k, "value": v})
			} else {
				code = "10"
			}
		case r.PathValue("action") == "Record.Remove":
			delete(recs, r.FormValue("record_id"))
		case strings.HasPrefix(r.PathValue("action"), "Record."):
			recs[k] = r.FormValue("value")
		}
		out(w, map[string]any{"status": map[string]string{"code": code}, "records": l})
	})
	mux.HandleFunc("/duck", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("token") != "good" || r.FormValue("domains") != "nas" {
			fmt.Fprint(w, "KO")
			return
		}
		recs["duck"] = r.FormValue("ip") + r.FormValue("txt") + r.FormValue("clear")
		fmt.Fprint(w, "OK")
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	cloudflareAPI, aliyunAPI, dnspodAPI, duckdnsAPI = s.URL+"/cf", s.URL+"/ali", s.URL+"/pod/", s.URL+"/duck"
	return recs
}

func TestDNS(t *testing.T) {
	ctx := t.Context()
	for kind, key := range map[string]string{"cloudflare": "good", "aliyun": "id, secret", "dnspod": "id,secret"} {
		recs := fakeDNS(t)
		for _, name := range []string{"example.com", "a.nas.example.com"} {
			for _, ip := range []string{"1.1.1.1", "2.2.2.2", "2.2.2.2"} {
				if err := setRecord(ctx, kind, key, name, "A", ip); err != nil || recs["A "+name] != ip {
					t.Fatal(kind, name, err, recs)
				}
			}
		}
		if err := dropRecord(ctx, kind, key, "example.com", "A", "2.2.2.2"); err != nil || len(recs) != 1 {
			t.Error(kind, err, recs)
		}
		if err := setRecord(ctx, kind, key, "nas.other.com", "A", "1.1.1.1"); err == nil || !strings.Contains(err.Error(), "nas.other.com") {
			t.Error(kind, err)
		}
		if setRecord(ctx, kind, "bad,key", "example.com", "A", "1.1.1.1") == nil {
			t.Error(kind, "accepted a bad key")
		}
	}
	recs := fakeDNS(t)
	if err := setRecord(ctx, "duckdns", "good", challenge+"nas.duckdns.org", "TXT", "v"); err != nil || recs["duck"] != "v" {
		t.Error(err, recs)
	}
	if setRecord(ctx, "duckdns", "bad", "nas.duckdns.org", "A", "1.1.1.1") == nil {
		t.Error("duckdns accepted a bad token")
	}
}

// Signature example from the Alibaba Cloud docs.
func TestAliyunSign(t *testing.T) {
	q, _ := url.ParseQuery("Format=XML&AccessKeyId=testid&Action=DescribeDomainRecords&SignatureMethod=HMAC-SHA1&DomainName=example.com&SignatureNonce=f59ed6a9-83fc-473b-9cc6-99c95df3856e&SignatureVersion=1.0&Version=2015-01-09&Timestamp=2016-03-24T16:41:54Z")
	if got := (aliyun{"testid", "testsecret"}).sign(q); got != "uRpHwaSEt3J+6KQD//svCh/x+pI=" {
		t.Error(got)
	}
}

func TestPublic(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "192.168.1.1": false, "100.64.1.1": false, "10.0.0.1": false, "": false} {
		if public(ip) != want {
			t.Error(ip)
		}
	}
}

// Needs a Pebble (the Let's Encrypt test server): PEBBLE_VA_ALWAYS_VALID=1, and YESNAS_TEST_ACME is its address.
func TestIssue(t *testing.T) {
	dir := os.Getenv("YESNAS_TEST_ACME")
	if dir == "" {
		t.Skip()
	}
	recs := fakeDNS(t)
	put := 0
	settle = func(_ context.Context, name, value string) {
		if recs["TXT "+name] == value {
			put++
		}
	}
	client := func() *acme.Client {
		return &acme.Client{DirectoryURL: dir, HTTPClient: &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}}
	}
	d := DDNS{Enabled: true, Provider: "cloudflare", Domain: "nas.example.com", Key: "good"}
	first, err := issue(t.Context(), client(), savedCert{}, d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := issue(t.Context(), client(), first, d)
	if err != nil || again.Account != first.Account || again.Cert == first.Cert {
		t.Fatal("renew", err)
	}
	s := &Service{}
	s.useCert(again)
	if s.Cert("NAS.example.com") == nil || s.Cert("example.com") != nil || put == 0 || len(recs) != 0 {
		t.Error("cert not used or records left", put, recs)
	}
}
