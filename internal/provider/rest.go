package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// rest is the small JSON-over-HTTP client the API-based adapters share: one place that
// turns a status code into "worth retrying" or "will not fix itself", and keeps the
// provider's own explanation in the message.
type rest struct {
	name    string // for messages: "digitalocean"
	base    string
	headers map[string]string
	http    *http.Client
}

func newRest(name, base string, headers map[string]string) *rest {
	return &rest{name: name, base: strings.TrimRight(base, "/"), headers: headers, http: &http.Client{Timeout: 15 * time.Second}}
}

// do sends a request (body is JSON-encoded when not nil) and decodes a JSON answer into out.
// A 404 comes back as errNotFound so callers can create what is missing.
func (c *rest) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return &Error{Err: fmt.Errorf("%s: %w", c.name, err), Retryable: true}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 300 {
		if out != nil && len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				return &Error{Err: fmt.Errorf("%s: unreadable answer", c.name), Retryable: true}
			}
		}
		return nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	e := &Error{Err: fmt.Errorf("%s: HTTP %d%s", c.name, resp.StatusCode, explain(raw))}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		e.Retryable, e.RetryAfter = true, 30*time.Second
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			e.RetryAfter = time.Duration(s) * time.Second
		}
	case resp.StatusCode >= 500:
		e.Retryable = true
	}
	return e
}

var errNotFound = errors.New("not found")

// explain pulls the provider's own message out of an error body, whichever of the usual
// JSON shapes it has ({"message":..}, {"detail":..}, {"error":..}, {"errors":[..]}).
func explain(raw []byte) string {
	var m struct {
		Message string `json:"message"`
		Detail  string `json:"detail"`
		Error   string `json:"error"`
		Errors  []any  `json:"errors"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	for _, s := range []string{m.Message, m.Detail, m.Error} {
		if s != "" {
			return ": " + clipText(s, 200)
		}
	}
	if len(m.Errors) > 0 {
		return ": " + clipText(fmt.Sprint(m.Errors[0]), 200)
	}
	return ""
}

func clipText(s string, n int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// longestZone picks the zone of the list that contains fqdn, preferring the longest.
func longestZone(zones []string, fqdn string) (string, bool) {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	best := ""
	for _, z := range zones {
		z = strings.ToLower(strings.TrimSuffix(z, "."))
		if (fqdn == z || strings.HasSuffix(fqdn, "."+z)) && len(z) > len(best) {
			best = z
		}
	}
	return best, best != ""
}

// subName is the part of fqdn left of the zone; "" for the zone itself.
func subName(fqdn, zone string) string {
	fqdn = strings.ToLower(strings.TrimSuffix(fqdn, "."))
	zone = strings.ToLower(strings.TrimSuffix(zone, "."))
	if fqdn == zone {
		return ""
	}
	return strings.TrimSuffix(fqdn, "."+zone)
}

func atLeast(ttl, min int) int {
	if ttl < min {
		return min
	}
	return ttl
}
