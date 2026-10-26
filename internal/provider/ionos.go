package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
)

// IonosBase is the root of IONOS's DNS API for domains registered or hosted at IONOS. (IONOS Cloud
// has a separate DNS service with its own tokens; this adapter is for the former.)
var IonosBase = "https://api.hosting.ionos.com/dns/v1"

func init() {
	register(Kind{
		ID:     "ionos",
		Label:  "IONOS",
		Fields: []Field{{Key: "apiKey", Label: "API key (prefix.secret)", Secret: true, Placeholder: "publicprefix.secret"}},
		Help: &Help{
			Text:  "Create an API key in the IONOS developer portal. It has two parts, a public prefix and a secret; enter them joined by a dot (prefix.secret). The domains must be managed in IONOS's DNS.",
			URL:   "https://developer.hosting.ionos.com/keys",
			Label: "Open IONOS's API keys",
		},
		RPS: 2,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ APIKey string }
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.APIKey) == "" {
			return nil, errors.New("ionos: API key is required")
		}
		key := strings.TrimSpace(c.APIKey)
		if !strings.Contains(key, ".") {
			return nil, errors.New("ionos: the API key is the public prefix and the secret joined by a dot (prefix.secret)")
		}
		return &ionos{c: newRest("ionos", IonosBase, map[string]string{"X-API-Key": key}), zones: map[string]string{}}, nil
	})
}

type ionos struct {
	c     *rest
	mu    sync.Mutex
	zones map[string]string // zone name -> IONOS zone id
}

type ionosZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ionosRecord struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Content  string `json:"content"`
	TTL      int    `json:"ttl"`
	Disabled bool   `json:"disabled"`
}

func (n *ionos) listZones(ctx context.Context) ([]ionosZone, error) {
	var zs []ionosZone
	if err := n.c.do(ctx, "GET", "/zones", nil, &zs); err != nil {
		return nil, err
	}
	return zs, nil
}

func (n *ionos) Verify(ctx context.Context) error {
	_, err := n.listZones(ctx)
	return err
}

func (n *ionos) ResolveZone(ctx context.Context, fqdn string) (string, error) {
	zs, err := n.listZones(ctx)
	if err != nil {
		return "", err
	}
	names := make([]string, len(zs))
	for i, z := range zs {
		names[i] = z.Name
	}
	if z, ok := longestZone(names, fqdn); ok {
		return z, nil
	}
	return "", fmt.Errorf("no domain in this IONOS account contains %s", fqdn)
}

// zoneID finds the id of a zone by name; ids are remembered because they do not change.
func (n *ionos) zoneID(ctx context.Context, zone string, refresh bool) (string, error) {
	zone = strings.ToLower(strings.TrimSuffix(zone, "."))
	n.mu.Lock()
	id, ok := n.zones[zone]
	n.mu.Unlock()
	if ok && !refresh {
		return id, nil
	}
	zs, err := n.listZones(ctx)
	if err != nil {
		return "", err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.zones = map[string]string{}
	for _, z := range zs {
		n.zones[strings.ToLower(strings.TrimSuffix(z.Name, "."))] = z.ID
	}
	if id, ok := n.zones[zone]; ok {
		return id, nil
	}
	return "", &Error{Err: fmt.Errorf("ionos: no zone %s in this account", zone)}
}

// Update sets the record to value: an existing record of that name and type is rewritten
// (only when something differs), otherwise one is created. IONOS takes the full name.
func (n *ionos) Update(ctx context.Context, rec Record, value string) error {
	err := n.update(ctx, rec, value, false)
	if errors.Is(err, errNotFound) { // the zone may have been recreated: look its id up again, once
		err = n.update(ctx, rec, value, true)
	}
	return err
}

func (n *ionos) update(ctx context.Context, rec Record, value string, refresh bool) error {
	id, err := n.zoneID(ctx, rec.Zone, refresh)
	if err != nil {
		return err
	}
	name := strings.ToLower(strings.TrimSuffix(rec.Name, "."))
	ttl := atLeast(rec.TTL, 60) // IONOS refuses anything shorter
	q := url.Values{"recordName": {name}, "recordType": {rec.Type}}
	var zone struct {
		Records []ionosRecord `json:"records"`
	}
	if err := n.c.do(ctx, "GET", "/zones/"+url.PathEscape(id)+"?"+q.Encode(), nil, &zone); err != nil {
		return err
	}
	body := map[string]any{"name": name, "type": rec.Type, "content": value, "ttl": ttl, "prio": 0, "disabled": false}
	for _, r := range zone.Records {
		if r.Type != rec.Type || !strings.EqualFold(strings.TrimSuffix(r.Name, "."), name) {
			continue // the filter should have removed these; do not rewrite someone else's record
		}
		if r.Content == value && r.TTL == ttl && !r.Disabled {
			return nil // already right: no write
		}
		return n.c.do(ctx, "PUT", "/zones/"+url.PathEscape(id)+"/records/"+url.PathEscape(r.ID), body, nil)
	}
	return n.c.do(ctx, "POST", "/zones/"+url.PathEscape(id)+"/records", []any{body}, nil)
}
