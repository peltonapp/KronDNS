package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// GandiBase is the LiveDNS API root.
var GandiBase = "https://api.gandi.net/v5/livedns"

func init() {
	register(Kind{
		ID:     "gandi",
		Label:  "Gandi",
		Fields: []Field{{Key: "token", Label: "Personal access token", Secret: true}},
		Help:   &Help{Text: "In Gandi's account settings, create a personal access token (Authentication options) with access to the domains you want, and permission to see and manage their domain records.", URL: "https://account.gandi.net/", Label: "Open your Gandi account"},
		RPS:    4,
	}, func(creds json.RawMessage) (Updater, error) {
		var c struct{ Token string }
		if err := json.Unmarshal(creds, &c); err != nil || strings.TrimSpace(c.Token) == "" {
			return nil, errors.New("gandi: token is required")
		}
		return &gandi{newRest("gandi", GandiBase, map[string]string{"Authorization": "Bearer " + strings.TrimSpace(c.Token)})}, nil
	})
}

type gandi struct{ c *rest }

func (g *gandi) Verify(ctx context.Context) error {
	return g.c.do(ctx, "GET", "/domains", nil, nil)
}

func (g *gandi) ResolveZone(ctx context.Context, fqdn string) (string, error) {
	var out []struct {
		FQDN string `json:"fqdn"`
	}
	if err := g.c.do(ctx, "GET", "/domains", nil, &out); err != nil {
		return "", err
	}
	names := make([]string, len(out))
	for i, x := range out {
		names[i] = x.FQDN
	}
	if z, ok := longestZone(names, fqdn); ok {
		return z, nil
	}
	return "", fmt.Errorf("no domain in this Gandi account contains %s", fqdn)
}

// Update replaces the record set with one value (PUT creates it when it is missing). The
// set holds a single address, which is what KronDNS keeps current.
func (g *gandi) Update(ctx context.Context, rec Record, value string) error {
	name := subName(rec.Name, rec.Zone)
	if name == "" {
		name = "@"
	}
	path := fmt.Sprintf("/domains/%s/records/%s/%s", url.PathEscape(rec.Zone), url.PathEscape(name), rec.Type)
	return g.c.do(ctx, "PUT", path, map[string]any{"rrset_values": []string{value}, "rrset_ttl": atLeast(rec.TTL, 300)}, nil)
}
