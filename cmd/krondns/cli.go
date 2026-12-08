package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/cli"
	"github.com/peltonapp/krondns/internal/config"
	"github.com/peltonapp/krondns/internal/engine"
	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/server"
	"github.com/peltonapp/krondns/internal/store"
)

// runCLI runs "krondns users|hosts|credentials|backup ..." against the same database
// and key as the server (the environment of the container holds both).
func runCLI(args []string) int {
	env := cli.Env{
		Stdout: os.Stdout, Stderr: os.Stderr, Stdin: os.Stdin,
		Open: openRuntime,
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		env.Password = func(prompt string) (string, error) {
			fmt.Fprint(os.Stderr, prompt)
			b, err := term.ReadPassword(int(syscall.Stdin))
			fmt.Fprintln(os.Stderr)
			return strings.TrimSpace(string(b)), err
		}
	}
	return cli.Run(context.Background(), args, env)
}

func openRuntime() (*cli.Runtime, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	if v := os.Getenv("KRONDNS_CLOUDFLARE_API"); v != "" {
		provider.CloudflareBase = strings.TrimRight(v, "/")
	}
	provider.AllowPrivateTargets = cfg.AllowPrivateTargets
	box, err := secrets.NewBox(cfg.SecretKey)
	if err != nil {
		return nil, nil, err
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, nil, err
	}
	dir := cfg.BackupDir
	if dir == "" {
		dir = backup.DefaultDir(cfg.DBPath)
	}
	backups, err := backup.New(st, dir, version, box.Fingerprint())
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	gate := auth.NewSetupGate()
	gate.Close()
	return &cli.Runtime{
		Store:   st,
		Backups: backups,
		Deps: server.Deps{
			DB: st.DB, Q: st.Q, Box: box, Gate: gate, Engine: engine.New(st.DB, st.Q, box),
			Version: version, Backups: backups,
		},
	}, func() { st.Close() }, nil
}
