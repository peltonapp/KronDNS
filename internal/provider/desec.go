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

// DesecBase is the deSEC API root.
var DesecBase = "https://desec.io/api/v1"

func init() {
	register(Kind{
		ID:     "desec",
		Label:  "deSEC",
		Fields: []Field{{Key: "token", Label: "API token", Secret: true}},
		Help:   &Help{Text: "deSEC is a free, non-profit DNS host. In its web interface open Token management and create a token. A token that may only manage DNS records is enough.", URL: "https://desec.io/tokens", Label: "Open deSEC's token page"},
		RPS:    2, // deSEC rate limits writes
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ Token string }
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.Token) == "" {
			return nil, errors.New("desec: token is required")
		}
		return &desec{c: newRest("desec", DesecBase, map[string]string{"Authorization": "Token " + strings.TrimSpace(c.Token)}), minTTL: map[string]int{}}, nil
	})
}

type desec struct {
	c      *rest
	mu     sync.Mutex
	minTTL map[string]int // zone -> the lowest TTL it accepts
}

func (d *desec) Verify(ctx context.Context) error { return d.c.do(ctx, "GET", "/domains/", nil, nil) }

func (d *desec) ResolveZone(ctx context.Context, fqdn string) (string, error) {
	var out []struct {
		Name string `json:"name"`
		TTL  int    `json:"minimum_ttl"`
	}
	if err := d.c.do(ctx, "GET", "/domains/", nil, &out); err != nil {
		return "", err
	}
	names := make([]string, len(out))
	d.mu.Lock()
	for i, x := range out {
		names[i] = x.Name
		if x.TTL > 0 {
			d.minTTL[x.Name] = x.TTL
		}
	}
	d.mu.Unlock()
	if z, ok := longestZone(names, fqdn); ok {
		return z, nil
	}
	return "", fmt.Errorf("no domain in this deSEC account contains %s", fqdn)
}

// floor is the lowest TTL the zone takes (3600 by default, which is what deSEC answers when
// asked for less), read once per zone.
func (d *desec) floor(ctx context.Context, zone string) int {
	d.mu.Lock()
	n, ok := d.minTTL[zone]
	d.mu.Unlock()
	if ok {
		return n
	}
	var out struct {
		TTL int `json:"minimum_ttl"`
	}
	n = 3600
	if err := d.c.do(ctx, "GET", "/domains/"+url.PathEscape(zone)+"/", nil, &out); err == nil && out.TTL > 0 {
		n = out.TTL
	}
	d.mu.Lock()
	d.minTTL[zone] = n
	d.mu.Unlock()
	return n
}

// Update sets the record set with a bulk PATCH, which creates a set that does not exist yet
// and replaces the records of one that does.
func (d *desec) Update(ctx context.Context, rec Record, value string) error {
	body := []map[string]any{{
		"subname": subName(rec.Name, rec.Zone), "type": rec.Type,
		"ttl": atLeast(rec.TTL, d.floor(ctx, rec.Zone)), "records": []string{value},
	}}
	return d.c.do(ctx, "PATCH", "/domains/"+url.PathEscape(rec.Zone)+"/rrsets/", body, nil)
}
