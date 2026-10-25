package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// DigitalOceanBase is the API root.
var DigitalOceanBase = "https://api.digitalocean.com/v2"

func init() {
	register(Kind{
		ID:     "digitalocean",
		Label:  "DigitalOcean",
		Fields: []Field{{Key: "token", Label: "API token", Secret: true}},
		Help:   &Help{Text: "Create a personal access token in the DigitalOcean control panel (API, Tokens). A custom scope with read and write on Domain is enough.", URL: "https://cloud.digitalocean.com/account/api/tokens", Label: "Open DigitalOcean's token page"},
		RPS:    4, // 5000 requests an hour
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ Token string }
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.Token) == "" {
			return nil, errors.New("digitalocean: token is required")
		}
		return &digitalocean{newRest("digitalocean", DigitalOceanBase, map[string]string{"Authorization": "Bearer " + strings.TrimSpace(c.Token)})}, nil
	})
}

type digitalocean struct{ c *rest }

type doRecord struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	Data string `json:"data"`
	TTL  int    `json:"ttl"`
}

// Verify lists one domain: it needs only the Domain scope the token is for.
func (d *digitalocean) Verify(ctx context.Context) error {
	if err := d.c.do(ctx, "GET", "/domains?per_page=1", nil, nil); err != nil {
		return err
	}
	return nil
}

func (d *digitalocean) ResolveZone(ctx context.Context, fqdn string) (string, error) {
	var out struct{ Domains []struct{ Name string } }
	if err := d.c.do(ctx, "GET", "/domains?per_page=200", nil, &out); err != nil {
		return "", err
	}
	names := make([]string, len(out.Domains))
	for i, x := range out.Domains {
		names[i] = x.Name
	}
	if z, ok := longestZone(names, fqdn); ok {
		return z, nil
	}
	return "", fmt.Errorf("no domain in this DigitalOcean account contains %s", fqdn)
}

func (d *digitalocean) Update(ctx context.Context, rec Record, value string) error {
	name := subName(rec.Name, rec.Zone)
	if name == "" {
		name = "@"
	}
	ttl := atLeast(rec.TTL, 30)
	q := url.Values{"name": {rec.Name}, "type": {rec.Type}}
	var found struct {
		Records []doRecord `json:"domain_records"`
	}
	if err := d.c.do(ctx, "GET", "/domains/"+rec.Zone+"/records?"+q.Encode(), nil, &found); err != nil && !errors.Is(err, errNotFound) {
		return err
	}
	for _, r := range found.Records {
		if r.Type == rec.Type && strings.EqualFold(r.Name, name) {
			if r.Data == value && r.TTL == ttl {
				return nil // already right: no write
			}
			return d.c.do(ctx, "PUT", fmt.Sprintf("/domains/%s/records/%d", rec.Zone, r.ID), map[string]any{"data": value, "ttl": ttl}, nil)
		}
	}
	return d.c.do(ctx, "POST", "/domains/"+rec.Zone+"/records", map[string]any{"type": rec.Type, "name": name, "data": value, "ttl": ttl}, nil)
}
