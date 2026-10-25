package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CloudflareBase is the API root; override it to go through an API proxy (KRONDNS_CLOUDFLARE_API).
var CloudflareBase = "https://api.cloudflare.com/client/v4"

// CloudflareTokenURL opens Cloudflare's "create token" page with the permissions KronDNS
// needs already chosen (zone read, DNS edit) and every zone selectable. It is a template
// link, so nothing is created until the person confirms in Cloudflare.
const CloudflareTokenURL = "https://dash.cloudflare.com/profile/api-tokens?permissionGroupKeys=" +
	"%5B%7B%22key%22%3A%22zone%22%2C%22type%22%3A%22read%22%7D%2C%7B%22key%22%3A%22dns%22%2C%22type%22%3A%22edit%22%7D%5D" +
	"&accountId=%2A&zoneId=all&name=KronDNS"

func init() {
	register(Kind{
		ID:     "cloudflare",
		Label:  "Cloudflare",
		Fields: []Field{{Key: "apiToken", Label: "API token (Zone.DNS edit)", Secret: true}},
		Help: &Help{
			Text:  "KronDNS needs a token that can read your zones and edit their DNS records, and nothing else. The button opens Cloudflare with those permissions filled in: choose the zones, create the token, then paste it below. If a permission is missing in the form, add Zone → Zone → Read and Zone → DNS → Edit yourself.",
			URL:   CloudflareTokenURL,
			Label: "Create the token at Cloudflare",
		},
		RPS: 4, // account limit is 1200 requests per 5 minutes
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct {
			APIToken string `json:"apiToken"`
		}
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.APIToken) == "" {
			return nil, errors.New("cloudflare: apiToken is required")
		}
		return &cloudflare{token: strings.TrimSpace(c.APIToken), base: CloudflareBase,
			http: &http.Client{Timeout: 15 * time.Second}, zones: map[string]string{}}, nil
	})
}

type cloudflare struct {
	token string
	base  string // overridable in tests
	http  *http.Client

	mu    sync.Mutex
	zones map[string]string // zone name -> id
}

type cfEnvelope struct {
	Success bool            `json:"success"`
	Errors  []cfError       `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type cfError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *cloudflare) do(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &Error{Err: fmt.Errorf("cloudflare: %w", err), Retryable: true}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var env cfEnvelope
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode < 300 && env.Success {
		return env.Result, nil
	}
	msg := fmt.Sprintf("cloudflare: HTTP %d", resp.StatusCode)
	if len(env.Errors) > 0 {
		msg += ": " + env.Errors[0].Message
	}
	e := &Error{Err: errors.New(msg)}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		e.Retryable = true
		e.RetryAfter = 30 * time.Second
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			e.RetryAfter = time.Duration(s) * time.Second
		}
	case resp.StatusCode >= 500:
		e.Retryable = true
	}
	return nil, e
}

func (c *cloudflare) Verify(ctx context.Context) error {
	raw, err := c.do(ctx, http.MethodGet, "/user/tokens/verify", nil)
	if err != nil {
		return err
	}
	var r struct{ Status string }
	json.Unmarshal(raw, &r)
	if r.Status != "active" {
		return &Error{Err: fmt.Errorf("cloudflare: token status is %q", r.Status)}
	}
	return nil
}

func (c *cloudflare) zoneID(ctx context.Context, zone string) (string, error) {
	c.mu.Lock()
	id, ok := c.zones[zone]
	c.mu.Unlock()
	if ok {
		return id, nil
	}
	raw, err := c.do(ctx, http.MethodGet, "/zones?name="+url.QueryEscape(zone), nil)
	if err != nil {
		return "", err
	}
	var zs []struct{ ID string }
	json.Unmarshal(raw, &zs)
	if len(zs) == 0 {
		return "", &Error{Err: fmt.Errorf("cloudflare: zone %q not found or the token cannot see it", zone)}
	}
	c.mu.Lock()
	c.zones[zone] = zs[0].ID
	c.mu.Unlock()
	return zs[0].ID, nil
}

// ttl: Cloudflare uses 1 for "automatic" and a 60 s minimum otherwise.
func cfTTL(t int) int {
	if t < 60 {
		return 1
	}
	return t
}

func (c *cloudflare) Update(ctx context.Context, rec Record, value string) error {
	zid, err := c.zoneID(ctx, rec.Zone)
	if err != nil {
		return err
	}
	q := fmt.Sprintf("/zones/%s/dns_records?type=%s&name=%s", zid, rec.Type, url.QueryEscape(rec.Name))
	raw, err := c.do(ctx, http.MethodGet, q, nil)
	if err != nil {
		return err
	}
	var existing []struct {
		ID      string `json:"id"`
		Content string `json:"content"`
		TTL     int    `json:"ttl"`
	}
	json.Unmarshal(raw, &existing)

	ttl := cfTTL(rec.TTL)
	if len(existing) == 0 {
		_, err = c.do(ctx, http.MethodPost, "/zones/"+zid+"/dns_records", map[string]any{
			"type": rec.Type, "name": rec.Name, "content": value, "ttl": ttl,
		})
		return err
	}
	cur := existing[0]
	if cur.Content == value && cur.TTL == ttl {
		return nil // already correct, no write
	}
	// PATCH keeps settings we do not manage, such as the proxied flag.
	_, err = c.do(ctx, http.MethodPatch, "/zones/"+zid+"/dns_records/"+cur.ID, map[string]any{
		"content": value, "ttl": ttl,
	})
	return err
}

// ResolveZone tries the name and each parent in turn (home.example.co.uk,
// example.co.uk, co.uk) and returns the first one the account has a zone for.
func (c *cloudflare) ResolveZone(ctx context.Context, fqdn string) (string, error) {
	labels := strings.Split(strings.TrimSuffix(strings.ToLower(fqdn), "."), ".")
	for i := 0; i <= len(labels)-2; i++ {
		cand := strings.Join(labels[i:], ".")
		if _, err := c.zoneID(ctx, cand); err == nil {
			return cand, nil
		} else if pe, ok := err.(*Error); ok && (pe.Retryable || !strings.Contains(pe.Error(), "not found")) {
			return "", err // auth or network trouble, not "no such zone"
		}
	}
	return "", &Error{Err: fmt.Errorf("cloudflare: none of the zones in this account contains %s", fqdn)}
}
