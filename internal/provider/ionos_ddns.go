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
)

// ionosDDNSAllowed says whether an address may be called as IONOS's Dynamic DNS service. It is typed in
// by a person, so it is held to https and IONOS's own API hosts (api.hosting.ionos.com and the ipv4. /
// ipv6. names under it); tests replace it to reach a local server.
var ionosDDNSAllowed = func(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	return u.Scheme == "https" && (host == "api.hosting.ionos.com" || strings.HasSuffix(host, ".api.hosting.ionos.com"))
}

func init() {
	register(Kind{
		ID:     "ionos-ddns",
		Label:  "IONOS Dynamic DNS (update address)",
		Fields: []Field{{Key: "updateUrl", Label: "Update address", Secret: true, Placeholder: "https://ipv4.api.hosting.ionos.com/dns/v1/dyndns?q=…"}},
		Help: &Help{
			Text: "For domains with IONOS nameservers. In IONOS's developer portal, create an API key, switch Dynamic DNS on for your domains (DNS API, Dynamic DNS, POST) and paste the updateUrl it returns. Every domain switched on gets the same address, so switch on only names KronDNS should manage. The address cannot be tested without changing records. To edit single records instead, use the IONOS credential.",
			URL:  "https://developer.hosting.ionos.de/docs/dns", Label: "Open IONOS's DNS API",
		},
		RPS: 0.2, // IONOS answers "rate limit exceeded" to frequent calls
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ UpdateURL string }
		if err := json.Unmarshal(creds, &c); err != nil {
			return nil, errors.New("ionos-ddns: update address is required")
		}
		u, err := httpURL(c.UpdateURL)
		if err != nil {
			return nil, fmt.Errorf("ionos-ddns: update address: %w", err)
		}
		if !ionosDDNSAllowed(u) {
			return nil, errors.New("ionos-ddns: the update address must be an https:// address on api.hosting.ionos.com, as IONOS shows it")
		}
		if u.Query().Get("q") == "" {
			return nil, errors.New("ionos-ddns: the update address must contain ?q=…, copy the whole updateUrl")
		}
		return &ionosDDNS{base: u, http: targetClient()}, nil
	})
}

type ionosDDNS struct {
	base *url.URL
	http *http.Client
}

// Verify only checks the address's form (done when the credential is built): the service has no
// call that tests the key, and calling it without an address would set the records to this server's.
func (d *ionosDDNS) Verify(context.Context) error { return nil }

// ResolveZone guesses the zone from the name: the service has no list of zones to ask, and the zone
// only labels the record here, because IONOS applies the address to the domains switched on.
func (d *ionosDDNS) ResolveZone(_ context.Context, fqdn string) (string, error) {
	return guessZone(nil, fqdn)
}

// Update sends the address as ipv4 or ipv6 according to the record, and nothing else besides the
// token. IONOS applies it to every domain switched on for this address; the name is not sent.
func (d *ionosDDNS) Update(ctx context.Context, rec Record, value string) error {
	param := "ipv4"
	if rec.Type == "AAAA" {
		param = "ipv6"
	}
	u := *d.base
	q := u.Query()
	q.Del("ipv4") // a pasted router address may still hold the <ipaddr> placeholders
	q.Del("ipv6")
	q.Set(param, value)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return &Error{Err: errors.New("ionos-ddns: the update address is not valid")}
	}
	req.Header.Set("User-Agent", "KronDNS")
	resp, err := d.http.Do(req)
	if err != nil {
		// The message may name the address, which holds the key: say what went wrong, not where.
		return &Error{Err: fmt.Errorf("ionos-ddns: %s", scrub(err)), Retryable: true}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return &Error{Err: errors.New("ionos-ddns: rate limit exceeded"), Retryable: true, RetryAfter: 5 * time.Minute}
	case resp.StatusCode >= 500:
		return &Error{Err: fmt.Errorf("ionos-ddns: HTTP %d", resp.StatusCode), Retryable: true, RetryAfter: time.Minute}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound:
		return &Error{Err: fmt.Errorf("ionos-ddns: HTTP %d, the update address was refused (switched off, or the key was deleted)", resp.StatusCode)}
	}
	return &Error{Err: fmt.Errorf("ionos-ddns: HTTP %d", resp.StatusCode)}
}
