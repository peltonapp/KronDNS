package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// PorkbunBase is the API root.
var PorkbunBase = "https://api.porkbun.com/api/json/v3"

func init() {
	register(Kind{
		ID:    "porkbun",
		Label: "Porkbun",
		Fields: []Field{
			{Key: "apiKey", Label: "API key", Secret: true},
			{Key: "secretKey", Label: "Secret API key", Secret: true},
		},
		Help: &Help{Text: "Create an API key in Porkbun's account settings, and switch on API access for each domain you want to use (Domain management, Details, API access).", URL: "https://porkbun.com/account/api", Label: "Open Porkbun's API page"},
		RPS:  1,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ APIKey, SecretKey string }
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.APIKey) == "" || strings.TrimSpace(c.SecretKey) == "" {
			return nil, errors.New("porkbun: both keys are required")
		}
		return &porkbun{c: newRest("porkbun", PorkbunBase, nil), key: strings.TrimSpace(c.APIKey), secret: strings.TrimSpace(c.SecretKey)}, nil
	})
}

type porkbun struct {
	c           *rest
	key, secret string
}

type pbReply struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Records []struct {
		ID      string `json:"id"`
		Content string `json:"content"`
		TTL     string `json:"ttl"`
	} `json:"records"`
}

// post sends the keys with every call (Porkbun has no header authentication) and turns an
// "ERROR" status, which comes with HTTP 200 or 400, into an error carrying its message.
func (p *porkbun) post(ctx context.Context, path string, extra map[string]any) (pbReply, error) {
	body := map[string]any{"apikey": p.key, "secretapikey": p.secret}
	for k, v := range extra {
		body[k] = v
	}
	var out pbReply
	err := p.c.do(ctx, "POST", path, body, &out)
	if errors.Is(err, errNotFound) {
		return out, &Error{Err: errors.New("porkbun: not found (is API access switched on for that domain?)")}
	}
	var pe *Error
	if errors.As(err, &pe) && !pe.Retryable {
		return out, err
	}
	if err != nil {
		return out, err
	}
	if out.Status != "SUCCESS" {
		return out, &Error{Err: fmt.Errorf("porkbun: %s", clipText(out.Message, 200))}
	}
	return out, nil
}

func (p *porkbun) Verify(ctx context.Context) error {
	_, err := p.post(ctx, "/ping", nil)
	return err
}

// ResolveZone tries the name, then what is left of it, until a domain that this account
// may manage answers (Porkbun has no "which zone holds this name" call).
func (p *porkbun) ResolveZone(ctx context.Context, fqdn string) (string, error) {
	labels := strings.Split(strings.ToLower(strings.TrimSuffix(fqdn, ".")), ".")
	for i := 0; i+2 <= len(labels); i++ {
		zone := strings.Join(labels[i:], ".")
		if _, err := p.post(ctx, "/dns/retrieve/"+url.PathEscape(zone), nil); err == nil {
			return zone, nil
		}
	}
	return "", fmt.Errorf("Porkbun has no domain with API access for %s", fqdn)
}

func (p *porkbun) Update(ctx context.Context, rec Record, value string) error {
	sub := subName(rec.Name, rec.Zone)
	ttl := strconv.Itoa(atLeast(rec.TTL, 600))
	existing, err := p.post(ctx, fmt.Sprintf("/dns/retrieveByNameType/%s/%s/%s", url.PathEscape(rec.Zone), rec.Type, url.PathEscape(sub)), nil)
	if err != nil {
		return err
	}
	if len(existing.Records) == 0 {
		_, err := p.post(ctx, "/dns/create/"+url.PathEscape(rec.Zone), map[string]any{"name": sub, "type": rec.Type, "content": value, "ttl": ttl})
		return err
	}
	if len(existing.Records) == 1 && existing.Records[0].Content == value && existing.Records[0].TTL == ttl {
		return nil
	}
	_, err = p.post(ctx, fmt.Sprintf("/dns/editByNameType/%s/%s/%s", url.PathEscape(rec.Zone), rec.Type, url.PathEscape(sub)), map[string]any{"content": value, "ttl": ttl})
	return err
}
