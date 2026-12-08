package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/peltonapp/krondns/internal/netsafe"
)

// AllowPrivateTargets lets the providers whose address the person types (a dyndns2 server, a
// custom URL) point at private networks. It is the operator's decision (the environment
// variable KRONDNS_ALLOW_PRIVATE_TARGETS), not a user's: by default a user on a shared
// instance cannot make the server call addresses inside its own network.
var AllowPrivateTargets = false

func targetClient() *http.Client { return netsafe.Client(AllowPrivateTargets, 15*time.Second) }

func httpURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("enter a full address starting with https://")
	}
	return u, nil
}

func init() {
	register(Kind{
		ID:    "dyndns2",
		Label: "Dynamic DNS service (dyndns2)",
		Fields: []Field{
			{Key: "server", Label: "Update address", Placeholder: "https://dynupdate.no-ip.com/nic/update"},
			{Key: "username", Label: "Username"},
			{Key: "password", Label: "Password or update key", Secret: true},
			{Key: "domain", Label: "Domains the names are under, separated by commas", Optional: true, Placeholder: "example.com, example.co.uk"},
		},
		Help: &Help{Text: "For any service that speaks the dyndns2 protocol that routers use: No-IP (https://dynupdate.no-ip.com/nic/update), Dynu (https://api.dynu.com/nic/update), DynDNS (https://members.dyndns.org/nic/update), FreeDNS (https://freedns.afraid.org/nic/update), Hurricane Electric (https://dyn.dns.he.net/nic/update) and many more. Use an https address, and the host name you created at the service as the host. The service decides what the username and password are, often an update key it shows you."},
		RPS:  0.5,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ Server string }
		json.Unmarshal(creds, &c)
		u, err := httpURL(c.Server)
		if err != nil {
			return nil, fmt.Errorf("dyndns2: update address: %w", err)
		}
		return newDyndns2("dyndns2", u.String(), creds, targetClient())
	})

	register(Kind{
		ID:    "customurl",
		Label: "Custom URL",
		Fields: []Field{
			{Key: "url", Label: "Address to call", Secret: true, Placeholder: "https://example.com/update?host={hostname}&ip={ip}&key=…"},
			{Key: "method", Label: "Method (GET or POST)", Optional: true, Placeholder: "GET"},
		},
		Help: &Help{Text: "Calls an address you choose whenever a record has to change, for anything without a ready-made adapter. {ip} is replaced by the new address, {hostname} by the full name and {type} by A or AAAA. Any 2xx answer counts as success. The address may hold a secret, so it is stored encrypted."},
		RPS:  1,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ URL, Method string }
		if err := json.Unmarshal(creds, &c); err != nil {
			return nil, errors.New("customurl: address is required")
		}
		if _, err := httpURL(strings.NewReplacer("{ip}", "x", "{hostname}", "x", "{type}", "A").Replace(c.URL)); err != nil {
			return nil, fmt.Errorf("customurl: %w", err)
		}
		if !strings.Contains(c.URL, "{ip}") {
			return nil, errors.New("customurl: the address must contain {ip}, or nothing says which address to set")
		}
		m := strings.ToUpper(strings.TrimSpace(c.Method))
		if m == "" {
			m = http.MethodGet
		}
		if m != http.MethodGet && m != http.MethodPost {
			return nil, errors.New("customurl: the method must be GET or POST")
		}
		return &customURL{tmpl: strings.TrimSpace(c.URL), method: m, http: targetClient()}, nil
	})
}

// customURL calls a templated address.
type customURL struct {
	tmpl, method string
	http         *http.Client
}

func (c *customURL) Update(ctx context.Context, rec Record, value string) error {
	esc := url.QueryEscape
	target := strings.NewReplacer("{ip}", esc(value), "{hostname}", esc(rec.Name), "{type}", esc(rec.Type)).Replace(c.tmpl)
	req, err := http.NewRequestWithContext(ctx, c.method, target, nil)
	if err != nil {
		return &Error{Err: errors.New("customurl: the address is not valid after filling it in")}
	}
	req.Header.Set("User-Agent", "KronDNS")
	resp, err := c.http.Do(req)
	if err != nil {
		// The message may name the address, which can hold a key: say what went wrong, not where.
		return &Error{Err: fmt.Errorf("customurl: %s", scrub(err)), Retryable: true}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return &Error{Err: fmt.Errorf("customurl: HTTP %d", resp.StatusCode), Retryable: true, RetryAfter: time.Minute}
	}
	return &Error{Err: fmt.Errorf("customurl: HTTP %d", resp.StatusCode)}
}

// scrub drops the URL from a transport error, keeping the reason.
func scrub(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}

// Verify cannot call the address without changing something, so it checks only what it can.
func (c *customURL) Verify(context.Context) error { return nil }

func (c *customURL) ResolveZone(_ context.Context, fqdn string) (string, error) {
	return guessZone(nil, fqdn)
}
