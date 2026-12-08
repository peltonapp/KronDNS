// Package scheduler runs KronDNS's long-lived in-process loops.
package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"time"

	"github.com/peltonapp/krondns/internal/ipdetect"
	"github.com/peltonapp/krondns/internal/store/db"
)

type Reporter interface {
	ReportIP(ctx context.Context, hostID int64, ip netip.Addr, source string) (bool, error)
}

type sources struct {
	STUN  []string `json:"stun"`
	HTTPS []string `json:"https"`
}

// DetectAndReport asks the configured sources for this server's public address and
// reports it for the given hosts. It returns the result even when only one family
// reached quorum, and an error when none did.
func DetectAndReport(ctx context.Context, q *db.Queries, rep Reporter, hosts []db.Host) (ipdetect.Result, error) {
	raw, err := q.GetSetting(ctx, "ip_sources")
	if err != nil {
		return ipdetect.Result{}, fmt.Errorf("ip_sources setting missing: %w", err)
	}
	var src sources
	if err := json.Unmarshal([]byte(raw), &src); err != nil {
		return ipdetect.Result{}, fmt.Errorf("ip_sources setting is not valid JSON")
	}
	res := (&ipdetect.Detector{HTTPS: src.HTTPS, STUN: src.STUN}).Detect(ctx)
	if !res.V4.IsValid() && !res.V6.IsValid() {
		return res, fmt.Errorf("no address reached quorum")
	}
	for _, h := range hosts {
		for _, ip := range []netip.Addr{res.V4, res.V6} {
			if !ip.IsValid() {
				continue
			}
			if _, err := rep.ReportIP(ctx, h.ID, ip, "detect"); err != nil {
				slog.Error("detect: report", "host", h.Name, "err", err)
			}
		}
	}
	return res, nil
}

// RunDetect finds the server's public address once per cycle and reports it for
// every host in detect mode. Hosts share one address, so the cost does not grow
// with the number of hosts, and nothing is contacted when no host needs it.
//
// How often is a setting (Settings, IP detection) that is read before every wait, so a change
// applies within seconds; def is used until one is saved, and "manual" turns the loop off.
func RunDetect(ctx context.Context, q *db.Queries, rep Reporter, def time.Duration) {
	cycle := func() {
		hosts, err := q.ListDetectHosts(ctx)
		if err != nil {
			slog.Error("detect: list hosts", "err", err)
			return
		}
		if len(hosts) == 0 {
			return
		}
		if _, err := DetectAndReport(ctx, q, rep, hosts); err != nil {
			slog.Warn("detect: leaving records unchanged", "reason", err)
		}
	}

	var last time.Time
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		if iv := LoadInterval(ctx, q, def); iv > 0 && time.Since(last) >= iv {
			last = time.Now()
			cycle()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
