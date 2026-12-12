package remote

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
)

const challenge = "_acme-challenge."

// savedCert is saved together with the account key, and the same account is used when renewing.
type savedCert struct{ Domain, Account, Cert, Key string }

func encodeKey(k *ecdsa.PrivateKey) (string, error) {
	b, err := x509.MarshalPKCS8PrivateKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})), err
}

func decodeKey(s string) crypto.Signer {
	if b, _ := pem.Decode([]byte(s)); b != nil {
		if k, err := x509.ParsePKCS8PrivateKey(b.Bytes); err == nil {
			if k, ok := k.(crypto.Signer); ok {
				return k
			}
		}
	}
	return nil
}

// issue requests a certificate from Let's Encrypt: it puts a record in DNS to prove the domain is its own, and needs no open ports.
func issue(ctx context.Context, c *acme.Client, old savedCert, d DDNS) (out savedCert, err error) {
	out = savedCert{Domain: d.Domain, Account: old.Account}
	if c.Key = decodeKey(old.Account); c.Key == nil {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return out, err
		}
		if out.Account, err = encodeKey(k); err != nil {
			return out, err
		}
		c.Key = k
	}
	if _, err := c.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return out, err
	}
	order, err := c.AuthorizeOrder(ctx, acme.DomainIDs(d.Domain))
	if err != nil {
		return out, err
	}
	for _, u := range order.AuthzURLs {
		if err := prove(ctx, c, u, d); err != nil {
			return out, err
		}
	}
	at := order.URI // not necessarily in what is returned later
	if order, err = c.WaitOrder(ctx, at); err != nil {
		return out, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return out, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{d.Domain}}, key)
	if err != nil {
		return out, err
	}
	chain, _, err := c.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil { // still being issued: fetch again when ready
		o, e := c.WaitOrder(ctx, at)
		if e != nil || o.CertURL == "" {
			return out, err
		}
		if chain, err = c.FetchCert(ctx, o.CertURL, true); err != nil {
			return out, err
		}
	}
	for _, der := range chain {
		out.Cert += string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	if out.Key, err = encodeKey(key); err != nil {
		return out, err
	}
	_, err = tls.X509KeyPair([]byte(out.Cert), []byte(out.Key))
	return out, err
}

func prove(ctx context.Context, c *acme.Client, u string, d DDNS) error {
	z, err := c.GetAuthorization(ctx, u)
	if err != nil || z.Status == acme.StatusValid {
		return err
	}
	i := slices.IndexFunc(z.Challenges, func(x *acme.Challenge) bool { return x.Type == "dns-01" })
	if i < 0 {
		return errors.New("This domain can't be verified with a DNS record")
	}
	value, err := c.DNS01ChallengeRecord(z.Challenges[i].Token)
	if err != nil {
		return err
	}
	name := challenge + d.Domain
	if err := setRecord(ctx, d.Provider, d.Key, name, "TXT", value); err != nil {
		return err
	}
	defer func() {
		if err := dropRecord(context.WithoutCancel(ctx), d.Provider, d.Key, name, "TXT", value); err != nil {
			slog.Warn("remove acme record", "err", err)
		}
	}()
	settle(ctx, name, value)
	if _, err := c.Accept(ctx, z.Challenges[i]); err != nil {
		return err
	}
	_, err = c.WaitAuthorization(ctx, z.URI)
	return err
}

// settle waits for the record to take effect on the domain's own server, at most 3 minutes; if it cannot be found it continues anyway, and the other side decides.
var settle = func(ctx context.Context, name, value string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var servers []*net.NS
	for at := strings.TrimPrefix(name, challenge); strings.Contains(at, ".") && len(servers) == 0; _, at, _ = strings.Cut(at, ".") {
		servers, _ = net.DefaultResolver.LookupNS(ctx, at)
	}
	for ctx.Err() == nil {
		ready := len(servers) > 0
		for _, s := range servers {
			r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(s.Host, "53"))
			}}
			txt, _ := r.LookupTXT(ctx, name+".")
			ready = ready && slices.Contains(txt, value)
		}
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second): // wait a bit longer after it takes effect, since servers in different places are not fully in sync
		}
		if ready {
			return
		}
	}
}
