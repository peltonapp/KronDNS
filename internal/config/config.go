// Package config loads runtime configuration from the environment.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

type Config struct {
	Addr   string // KRONDNS_ADDR, listen address
	DBPath string // KRONDNS_DB, SQLite file path
	// SecretKey is the base64 master key used to encrypt provider credentials.
	SecretKey string // KRONDNS_SECRET_KEY
	// DetectInterval is how often the public address is re-detected (KRONDNS_DETECT_INTERVAL, default 60s, minimum 10s; the value saved in Settings takes over).
	DetectInterval time.Duration
	// UpdaterURL and UpdaterSecret reach the updater sidecar that performs in-app updates
	// (UPDATER_URL, UPDATER_SECRET). Without both, Settings only reports new versions.
	UpdaterURL    string
	UpdaterSecret string
	// BackupDir holds database backups (KRONDNS_BACKUP_DIR, default: "backups" beside the database).
	BackupDir string
	// AllowPrivateTargets lets providers whose address a user types (a dyndns2 server, a custom
	// URL) reach private networks (KRONDNS_ALLOW_PRIVATE_TARGETS=true). Off by default.
	AllowPrivateTargets bool
	// TrustedProxies are the reverse proxies whose X-Forwarded-For / X-Real-IP headers are believed
	// (KRONDNS_TRUSTED_PROXIES, comma-separated addresses or CIDRs). Empty by default, so the
	// headers are ignored and the address of the TCP peer is used.
	TrustedProxies []netip.Prefix
	// ReleasesAPI overrides where the latest release is looked up (KRONDNS_RELEASES_API).
	ReleasesAPI string
}

func Load() (Config, error) {
	c := Config{
		Addr:      getenv("KRONDNS_ADDR", ":8080"),
		DBPath:    getenv("KRONDNS_DB", "krondns.db"),
		SecretKey: os.Getenv("KRONDNS_SECRET_KEY"),

		UpdaterURL:    strings.TrimRight(os.Getenv("UPDATER_URL"), "/"),
		UpdaterSecret: os.Getenv("UPDATER_SECRET"),
		ReleasesAPI:   os.Getenv("KRONDNS_RELEASES_API"),
		BackupDir:     os.Getenv("KRONDNS_BACKUP_DIR"),

		AllowPrivateTargets: strings.EqualFold(os.Getenv("KRONDNS_ALLOW_PRIVATE_TARGETS"), "true"),
	}
	if c.UpdaterURL != "" {
		if u, err := url.Parse(c.UpdaterURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return c, fmt.Errorf("UPDATER_URL must be an http(s) URL, e.g. http://updater:8081")
		}
	}
	proxies, err := ParseProxies(os.Getenv("KRONDNS_TRUSTED_PROXIES"))
	if err != nil {
		return c, fmt.Errorf("KRONDNS_TRUSTED_PROXIES: %w", err)
	}
	c.TrustedProxies = proxies
	c.DetectInterval = 60 * time.Second
	if v := os.Getenv("KRONDNS_DETECT_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 10*time.Second {
			return c, fmt.Errorf("KRONDNS_DETECT_INTERVAL must be a duration of at least 10s, e.g. 60s")
		}
		c.DetectInterval = d
	}
	if c.SecretKey == "" {
		return c, fmt.Errorf("KRONDNS_SECRET_KEY is required")
	}
	return c, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// ParseProxies reads a comma-separated list of addresses and CIDR ranges ("10.0.0.0/8, 172.18.0.2").
func ParseProxies(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("%q is not an address or a CIDR range", part)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}
