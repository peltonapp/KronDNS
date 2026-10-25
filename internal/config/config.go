// Package config loads runtime configuration from the environment.
package config

import (
	"fmt"
	"os"
	"time"
)

type Config struct {
	Addr   string // KRONDNS_ADDR, listen address
	DBPath string // KRONDNS_DB, SQLite file path
	// SecretKey is the base64 master key used to encrypt provider credentials.
	SecretKey string // KRONDNS_SECRET_KEY
	// DetectInterval is how often the public address is re-detected (KRONDNS_DETECT_INTERVAL, default 60s, minimum 15s).
	DetectInterval time.Duration
}

func Load() (Config, error) {
	c := Config{
		Addr:      getenv("KRONDNS_ADDR", ":8080"),
		DBPath:    getenv("KRONDNS_DB", "krondns.db"),
		SecretKey: os.Getenv("KRONDNS_SECRET_KEY"),
	}
	c.DetectInterval = 60 * time.Second
	if v := os.Getenv("KRONDNS_DETECT_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 15*time.Second {
			return c, fmt.Errorf("KRONDNS_DETECT_INTERVAL must be a duration of at least 15s, e.g. 60s")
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
