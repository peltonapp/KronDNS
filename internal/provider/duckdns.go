package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DuckDNSBase is the update endpoint.
var DuckDNSBase = "https://www.duckdns.org/update"

var duckToken = regexp.MustCompile(`^[0-9a-fA-F-]{32,40}$`)

func init() {
	register(Kind{
		ID:     "duckdns",
		Label:  "DuckDNS",
		Fields: []Field{{Key: "token", Label: "Token", Secret: true}},
		Help:   &Help{Text: "DuckDNS gives free names under duckdns.org. Sign in on duckdns.org, create your sub domain there, and copy the token shown at the top of the page. One token covers all your sub domains. Only IPv4 (A records) is supported.", URL: "https://www.duckdns.org/", Label: "Open DuckDNS"},
		RPS:    0.5,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ Token string }
		if err := json.Unmarshal(creds, &c); err != nil || !duckToken.MatchString(strings.TrimSpace(c.Token)) {
			return nil, errors.New("duckdns: the token is the 36-character code shown on duckdns.org")
		}
		return &duckdns{token: strings.TrimSpace(c.Token), http: &http.Client{Timeout: 15 * time.Second}}, nil
	})
}

type duckdns struct {
	token string
	http  *http.Client
}

func (d *duckdns) sub(fqdn string) (string, error) {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	if parent, wild := strings.CutPrefix(fqdn, "*."); wild {
		return "", &Error{Err: fmt.Errorf("duckdns: every name under %s already points to the same address, so use %s instead of a wildcard", parent, parent)}
	}
	name, ok := strings.CutSuffix(fqdn, ".duckdns.org")
	if !ok || name == "" || strings.Contains(name, ".") {
		return "", &Error{Err: fmt.Errorf("duckdns: %s is not a name directly under duckdns.org (like home.duckdns.org)", fqdn)}
	}
	return name, nil
}

func (d *duckdns) Update(ctx context.Context, rec Record, value string) error {
	sub, err := d.sub(rec.Name)
	if err != nil {
		return err
	}
	// DuckDNS fills in the caller's own address for whichever of ip and ipv6 is missing, so an
	// IPv6-only update could overwrite the IPv4 address with this server's. Only A is supported.
	if rec.Type != "A" {
		return &Error{Err: errors.New("duckdns: only IPv4 (A records) is supported, because an IPv6 update could overwrite the IPv4 address")}
	}
	q := url.Values{"domains": {sub}, "token": {d.token}, "ip": {value}, "verbose": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, DuckDNSBase+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return &Error{Err: fmt.Errorf("duckdns: %s", scrub(err)), Retryable: true}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	first, _, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	switch {
	case resp.StatusCode >= 500:
		return &Error{Err: fmt.Errorf("duckdns: server error %d", resp.StatusCode), Retryable: true}
	case strings.EqualFold(first, "OK"):
		return nil
	}
	// DuckDNS answers only KO, for a wrong token and a sub domain that is not yours alike.
	return &Error{Err: errors.New("duckdns: refused (KO): check the token and that the sub domain exists in your account")}
}

// Verify cannot ask without updating: the endpoint has no check-only call.
func (d *duckdns) Verify(context.Context) error { return nil }

func (d *duckdns) ResolveZone(_ context.Context, fqdn string) (string, error) {
	if _, err := d.sub(fqdn); err != nil {
		return "", errors.New("DuckDNS names look like home.duckdns.org")
	}
	return "duckdns.org", nil
}
