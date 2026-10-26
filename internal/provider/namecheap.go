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
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

// NamecheapBase is Namecheap's dynamic DNS endpoint.
var NamecheapBase = "https://dynamicdns.park-your-domain.com/update"

func init() {
	register(Kind{
		ID:    "namecheap",
		Label: "Namecheap",
		Fields: []Field{
			{Key: "domain", Label: "Domains, separated by commas", Placeholder: "example.com, example.org"},
			{Key: "password", Label: "Dynamic DNS password", Secret: true},
		},
		Help: &Help{Text: "In Namecheap, open the domain, Advanced DNS, turn on Dynamic DNS and copy its password. Namecheap gives every domain its own password: list several domains here only if they all use the same one, otherwise add one credential per domain. The host (A record) must already exist there. Only IPv4 (A records) is supported."},
		RPS:  1,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ Domain, Password string }
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.Domain) == "" || c.Password == "" {
			return nil, errors.New("namecheap: domain and password are required")
		}
		domains, err := splitDomains(c.Domain)
		if err != nil || len(domains) == 0 {
			if err == nil {
				err = errors.New("enter at least one domain")
			}
			return nil, fmt.Errorf("namecheap: domains: %w", err)
		}
		return &namecheap{domains: domains, pass: c.Password, base: NamecheapBase,
			http: &http.Client{Timeout: 15 * time.Second}}, nil
	})
}

type namecheap struct {
	domains    []string // the domains this credential covers
	pass, base string
	http       *http.Client
}

type ncResponse struct {
	ErrCount int    `xml:"ErrCount"`
	Err1     string `xml:"errors>Err1"`
	IP       string `xml:"IP"`
}

func (n *namecheap) call(ctx context.Context, host, domain, ip string) (ncResponse, error) {
	q := url.Values{"host": {host}, "domain": {domain}, "password": {n.pass}}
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
	if err := xml.Unmarshal(normalizeXML(raw), &out); err != nil {
		return out, &Error{Err: fmt.Errorf("namecheap: unreadable answer (HTTP %d)", resp.StatusCode), Retryable: true}
	}
	return out, nil
}

var xmlDecl = regexp.MustCompile(`(?i)^\s*<\?xml[^>]*\?>`)

// normalizeXML makes Namecheap's answer readable. Its XML says encoding="utf-16" while the bytes are
// plain UTF-8, which Go's parser refuses ("unreadable answer"). CronDNS works around it the same way:
// the declaration is replaced by a correct one. An answer that really is UTF-16 (a byte order mark)
// is converted first.
func normalizeXML(raw []byte) []byte {
	if len(raw) >= 2 && ((raw[0] == 0xFF && raw[1] == 0xFE) || (raw[0] == 0xFE && raw[1] == 0xFF)) {
		big := raw[0] == 0xFE
		u := make([]uint16, 0, len(raw)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			if big {
				u = append(u, uint16(raw[i])<<8|uint16(raw[i+1]))
			} else {
				u = append(u, uint16(raw[i+1])<<8|uint16(raw[i]))
			}
		}
		raw = []byte(string(utf16.Decode(u)))
	}
	raw = []byte(strings.TrimPrefix(string(raw), "\ufeff"))
	return xmlDecl.ReplaceAll(raw, []byte(`<?xml version="1.0" encoding="UTF-8"?>`))
}

// hostPart splits a full name into the listed domain it lies in and the name inside it ("@" for
// the domain itself).
func (n *namecheap) hostPart(fqdn string) (host, domain string, err error) {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	domain, ok := pickDomain(n.domains, fqdn)
	if !ok {
		return "", "", &Error{Err: fmt.Errorf("namecheap: %s is not inside %s, the domains of this credential", fqdn, strings.Join(n.domains, ", "))}
	}
	if fqdn == domain {
		return "@", domain, nil
	}
	return strings.TrimSuffix(fqdn, "."+domain), domain, nil
}

func (n *namecheap) Update(ctx context.Context, rec Record, value string) error {
	if rec.Type != "A" {
		return &Error{Err: errors.New("namecheap: dynamic DNS only updates A records (IPv4)")}
	}
	host, domain, err := n.hostPart(rec.Name)
	if err != nil {
		return err
	}
	out, err := n.call(ctx, host, domain, value)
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
	if d, ok := pickDomain(n.domains, fqdn); ok {
		return d, nil
	}
	return "", fmt.Errorf("%s is not inside %s, the domains of this credential", strings.ToLower(strings.TrimSuffix(fqdn, ".")), strings.Join(n.domains, ", "))
}
