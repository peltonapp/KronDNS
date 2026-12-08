package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/config"
	"github.com/peltonapp/krondns/internal/engine"
	"github.com/peltonapp/krondns/internal/notify"
	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/scheduler"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/server"
	"github.com/peltonapp/krondns/internal/store"
	"github.com/peltonapp/krondns/internal/updates"
	vers "github.com/peltonapp/krondns/internal/version"
	"github.com/peltonapp/krondns/web"
)

// version is set at build time: -ldflags "-X main.version=1.2.3". Anything else is
// a development build.
var version = "0.0.0-indev" // keep equal to version.Dev

func main() {
	if len(os.Args) > 1 {
		switch cmd := os.Args[1]; cmd {
		case "healthcheck":
			os.Exit(healthcheck())
		case "version", "--version":
			fmt.Println(version)
			return
		case "serve":
			// the default
		default:
			os.Exit(runCLI(os.Args[1:]))
		}
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// webURL turns a listen address into something clickable.
func webURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// healthcheck lets the distroless image probe itself (no curl in the image).
func healthcheck() int {
	addr := os.Getenv("KRONDNS_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if v := os.Getenv("KRONDNS_CLOUDFLARE_API"); v != "" {
		provider.CloudflareBase = strings.TrimRight(v, "/")
	}
	provider.AllowPrivateTargets = cfg.AllowPrivateTargets
	server.TrustedProxies = cfg.TrustedProxies
	box, err := secrets.NewBox(cfg.SecretKey)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	// Until the first admin exists, a one-time code (logged here) gates the wizard.
	gate := auth.NewSetupGate()
	if n, err := st.Q.CountUsers(context.Background()); err != nil {
		return err
	} else if n > 0 {
		gate.Close()
	} else {
		gate.Announce(webURL(cfg.Addr))
	}

	eng := engine.New(st.DB, st.Q, box)

	spa, err := web.Assets()
	if err != nil {
		return err
	}
	backupDir := cfg.BackupDir
	if backupDir == "" {
		backupDir = backup.DefaultDir(cfg.DBPath)
	}
	backups, err := backup.New(st, backupDir, version, box.Fingerprint())
	if err != nil {
		return err
	}
	alerts := notify.New(st.Q, server.InstanceName(st.Q), notify.EmailChannel{Mail: server.NewMailer(st.Q, box)})
	alerts.Box = box
	eng.OnEvent = alerts.Publish
	checker := updates.New(cfg.ReleasesAPI, version)
	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: server.New(spa, server.Deps{
			DB: st.DB, Q: st.Q, Box: box, Gate: gate, Engine: eng, Version: version, DetectDefault: cfg.DetectInterval,
			Backups: backups, Updates: checker, Updater: server.UpdaterConfig{URL: cfg.UpdaterURL, Secret: cfg.UpdaterSecret},
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go eng.Run(ctx)
	go scheduler.RunDetect(ctx, st.Q, eng, cfg.DetectInterval)
	go alerts.Run(ctx)
	go backups.RunDaily(ctx, server.BackupSchedule(st.Q))
	go server.RunAuditCleanup(ctx, st.Q)
	if !vers.IsDev(version) {
		// A development build has nothing to update to, so it never asks.
		go checker.Run(ctx, server.AutoUpdateCheck(st.Q), time.Minute, 24*time.Hour)
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	slog.Info("listening", "addr", cfg.Addr, "version", version)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
