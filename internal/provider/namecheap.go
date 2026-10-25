package provider

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// NamecheapBase is Namecheap's dynamic DNS endpoint.
var NamecheapBase = "https://dynamicdns.park-your-domain.com/update"

func init() {
	register(Kind{
		ID:    "namecheap",
		Label: "Namecheap",
		Fields: []Field{
			{Key: "domain", Label: "Domain (e.g. example.com)"},
			{Key: "password", Label: "Dynamic DNS password", Secret: true},
		},
		Help: &Help{Text: "In Namecheap, open the domain, Advanced DNS, turn on Dynamic DNS and copy its password. Each domain has its own password, so add one credential per domain. The host (A record) must already exist there. Only IPv4 (A records) is supported."},
		RPS:  1,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ Domain, Password string }
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.Domain) == "" || c.Password == "" {
			return nil, errors.New("namecheap: domain and password are required")
		}
		return &namecheap{domain: strings.ToLower(strings.TrimSpace(c.Domain)), pass: c.Password, base: NamecheapBase,
			http: &http.Client{Timeout: 15 * time.Second}}, nil
	})
}

type namecheap struct {
	domain, pass, base string
	http               *http.Client
}

type ncResponse struct {
	ErrCount int    `xml:"ErrCount"`
	Err1     string `xml:"errors>Err1"`
	IP       string `xml:"IP"`
}

func (n *namecheap) call(ctx context.Context, host, ip string) (ncResponse, error) {
	q := url.Values{"host": {host}, "domain": {n.domain}, "password": {n.pass}}
	if ip != "" {
		q.Set("ip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.base+"?"+q.Encode(), nil)
	if err != nil {
		return ncResponse{}, err
	}
	req.Header.Set("User-Agent", "KronDNS")
	resp, err := n.http.Do(req)
	if err != nil {
		return ncResponse{}, &Error{Err: fmt.Errorf("namecheap: %w", err), Retryable: true}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return ncResponse{}, &Error{Err: fmt.Errorf("namecheap: HTTP %d", resp.StatusCode), Retryable: true, RetryAfter: time.Minute}
	}
	var out ncResponse
	if err := xml.Unmarshal(raw, &out); err != nil {
		return out, &Error{Err: fmt.Errorf("namecheap: unreadable answer (HTTP %d)", resp.StatusCode), Retryable: true}
	}
	return out, nil
}

// hostPart is the name inside the domain: "@" for the domain itself.
func (n *namecheap) hostPart(fqdn string) (string, error) {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	switch {
	case fqdn == n.domain:
		return "@", nil
	case strings.HasSuffix(fqdn, "."+n.domain):
		return strings.TrimSuffix(fqdn, "."+n.domain), nil
	}
	return "", &Error{Err: fmt.Errorf("namecheap: %s is not inside %s, the domain of this credential", fqdn, n.domain)}
}

func (n *namecheap) Update(ctx context.Context, rec Record, value string) error {
	if rec.Type != "A" {
		return &Error{Err: errors.New("namecheap: dynamic DNS only updates A records (IPv4)")}
	}
	host, err := n.hostPart(rec.Name)
	if err != nil {
		return err
	}
	out, err := n.call(ctx, host, value)
	if err != nil {
		return err
	}
	if out.ErrCount > 0 {
		msg := strings.TrimSpace(out.Err1)
		if msg == "" {
			msg = "the update was refused"
		}
		// A wrong password or an unknown host will not fix itself: no retries.
		return &Error{Err: fmt.Errorf("namecheap: %s", msg)}
	}
	return nil
}

// Verify cannot check the password without touching DNS: Namecheap's endpoint has no
// "check only" call, and a call without an ip would set the record to the caller's address.
// So the credential is accepted as typed and a wrong password shows up on the first update.
func (n *namecheap) Verify(context.Context) error { return nil }

func (n *namecheap) ResolveZone(_ context.Context, fqdn string) (string, error) {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	if fqdn == n.domain || strings.HasSuffix(fqdn, "."+n.domain) {
		return n.domain, nil
	}
	return "", fmt.Errorf("%s is not inside %s, the domain of this credential", fqdn, n.domain)
}
