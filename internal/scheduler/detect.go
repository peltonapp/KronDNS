// Package scheduler runs KronDNS's long-lived in-process loops.
package scheduler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"time"

	"github.com/TRC-Loop/krondns/internal/ipdetect"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

type Reporter interface {
	ReportIP(ctx context.Context, hostID int64, ip netip.Addr, source string) (bool, error)
}

type sources struct {
	STUN  []string `json:"stun"`
	HTTPS []string `json:"https"`
}

// RunDetect finds the server's public address once per cycle and reports it for
// every host in detect mode. Hosts share one address, so the cost does not grow
// with the number of hosts, and nothing is contacted when no host needs it.
func RunDetect(ctx context.Context, q *db.Queries, rep Reporter, interval time.Duration) {
	cycle := func() {
		hosts, err := q.ListDetectHosts(ctx)
		if err != nil {
			slog.Error("detect: list hosts", "err", err)
			return
		}
		if len(hosts) == 0 {
			return
		}
		raw, err := q.GetSetting(ctx, "ip_sources")
		if err != nil {
			slog.Error("detect: ip_sources setting missing", "err", err)
			return
		}
		var src sources
		if json.Unmarshal([]byte(raw), &src) != nil {
			slog.Error("detect: ip_sources setting is not valid JSON")
			return
		}
		res := (&ipdetect.Detector{HTTPS: src.HTTPS, STUN: src.STUN}).Detect(ctx)
		if !res.V4.IsValid() && !res.V6.IsValid() {
			slog.Warn("detect: no address reached quorum, leaving records unchanged")
			return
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
	}

	cycle()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cycle()
		}
	}
}
