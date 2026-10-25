// Package config loads runtime configuration from the environment.
package config

import (
	"fmt"
	"os"
)

type Config struct {
	Addr   string // KRONDNS_ADDR, listen address
	DBPath string // KRONDNS_DB, SQLite file path
	// SecretKey is the base64 master key used to encrypt provider credentials.
	SecretKey string // KRONDNS_SECRET_KEY
}

func Load() (Config, error) {
	c := Config{
		Addr:      getenv("KRONDNS_ADDR", ":8080"),
		DBPath:    getenv("KRONDNS_DB", "krondns.db"),
		SecretKey: os.Getenv("KRONDNS_SECRET_KEY"),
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
