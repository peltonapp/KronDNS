package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// StratoBase is the update endpoint of Strato's dynamic DNS (it speaks the dyndns2 protocol).
var StratoBase = "https://dyndns.strato.com/nic/update"

func init() {
	register(Kind{
		ID:    "strato",
		Label: "Strato",
		Fields: []Field{
			{Key: "username", Label: "DynDNS user name (usually the domain)"},
			{Key: "password", Label: "DynDNS password", Secret: true},
		},
		Help: &Help{Text: "In your Strato account, turn on DynDNS for the domain and set its password. The user name is normally the domain itself. One credential covers one domain."},
		RPS:  0.5, // dyndns2 servers answer "abuse" to hammering
	}, func(creds json.RawMessage) (Updater, error) {
		d, err := newDyndns2("strato", StratoBase, creds, http.DefaultClient)
		return d, err
	})
}

// dyndns2 updates records through the dyndns2 protocol (HTTP basic auth, hostname and
// myip in the query, a one-line answer). It knows no zones, so the zone is whatever the
// credential's user name is, when that is a domain, and otherwise the last two labels.
type dyndns2 struct {
	name, base, user, pass string
	zones                  []string // the domains the names are under, when the credential says so
	http                   *http.Client
}

func newDyndns2(name, base string, creds json.RawMessage, hc *http.Client) (*dyndns2, error) {
	var c struct{ Username, Password, Domain string }
	if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.Username) == "" || c.Password == "" {
		return nil, fmt.Errorf("%s: username and password are required", name)
	}
	if hc == nil || hc == http.DefaultClient {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	zones, err := splitDomains(c.Domain)
	if err != nil {
		return nil, fmt.Errorf("%s: domains: %w", name, err)
	}
	if len(zones) == 0 {
		// Strato and some others use the domain as the user name.
		zones, _ = splitDomains(c.Username)
	}
	return &dyndns2{name: name, base: base, user: strings.TrimSpace(c.Username), pass: c.Password, zones: zones, http: hc}, nil
}

func (d *dyndns2) call(ctx context.Context, hostname, ip string) (string, error) {
	q := url.Values{}
	if hostname != "" {
		q.Set("hostname", hostname)
	}
	if ip != "" {
		q.Set("myip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.base+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(d.user, d.pass)
	req.Header.Set("User-Agent", "KronDNS")
	resp, err := d.http.Do(req)
	if err != nil {
		return "", &Error{Err: fmt.Errorf("%s: %w", d.name, err), Retryable: true}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	body := strings.TrimSpace(string(raw))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return body, &Error{Err: fmt.Errorf("%s: the user name or password was refused", d.name)}
	case resp.StatusCode == http.StatusTooManyRequests:
		return body, &Error{Err: fmt.Errorf("%s: too many requests", d.name), Retryable: true, RetryAfter: time.Minute}
	case resp.StatusCode >= 500:
		return body, &Error{Err: fmt.Errorf("%s: server error %d", d.name, resp.StatusCode), Retryable: true}
	}
	return body, nil
}

// answer turns a dyndns2 reply into an error, or nil when the record is now as asked.
func (d *dyndns2) answer(body string) error {
	code, _, _ := strings.Cut(strings.ToLower(body), " ")
	fail := func(msg string, retry bool) error {
		e := &Error{Err: fmt.Errorf("%s: %s", d.name, msg), Retryable: retry}
		if retry {
			e.RetryAfter = time.Minute
		}
		return e
	}
	switch code {
	case "good", "nochg":
		return nil
	case "badauth":
		return fail("the user name or password was refused", false)
	case "nohost":
		return fail("that host name is not set up for dynamic DNS in this account", false)
	case "notfqdn":
		return fail("that is not a full host name", false)
	case "badagent":
		return fail("the service refused this client", false)
	case "abuse":
		return fail("the service says too many updates were sent (abuse); waiting", true)
	case "911", "dnserr":
		return fail("the service reports a problem on its side", true)
	}
	return fail(fmt.Sprintf("unexpected answer %q", body), true)
}

func (d *dyndns2) Update(ctx context.Context, rec Record, value string) error {
	body, err := d.call(ctx, rec.Name, value)
	if err != nil {
		return err
	}
	return d.answer(body)
}

// Verify sends no host name: a service that knows the credentials answers about the missing
// name, a service that does not answers badauth.
func (d *dyndns2) Verify(ctx context.Context) error {
	body, err := d.call(ctx, "", "")
	if err != nil {
		return err
	}
	if strings.HasPrefix(strings.ToLower(body), "badauth") {
		return &Error{Err: errors.New(d.name + ": the user name or password was refused")}
	}
	return nil
}

func (d *dyndns2) ResolveZone(_ context.Context, fqdn string) (string, error) {
	return guessZone(d.zones, fqdn)
}

// guessZone is the longest configured domain fqdn belongs to, else the last two labels.
func guessZone(configured []string, fqdn string) (string, error) {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	if d, ok := pickDomain(configured, fqdn); ok {
		return d, nil
	}
	parts := strings.Split(fqdn, ".")
	if len(parts) < 2 {
		return "", fmt.Errorf("%q is not a domain name", fqdn)
	}
	return strings.Join(parts[len(parts)-2:], "."), nil
}
