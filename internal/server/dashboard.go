package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/TRC-Loop/krondns/internal/store/db"
)

type dayCount struct {
	Day     string `json:"day"`
	Updates int64  `json:"updates"`
	Changes int64  `json:"changes"`
	Failed  int64  `json:"failed"`
}

type activityJSON struct {
	ID        int64           `json:"id"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt string          `json:"createdAt"`
}

const chartDays = 14

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request, u db.User) {
	ctx := r.Context()
	nHosts, err := s.Q.CountHosts(ctx, u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}

	nCreds, _ := s.Q.CountProviders(ctx, u.ID)
	counts := map[string]int64{"ok": 0, "pending": 0, "error": 0, "drifted": 0}
	var total int64
	if rows, err := s.Q.RecordStatusCounts(ctx, u.ID); err == nil {
		for _, row := range rows {
			counts[row.Status] = row.N
			total += row.N
		}
	}

	// "Current IP": the most recently updated address, preferring hosts that
	// detect it themselves (that is this server's own public address).
	ips := map[string]string{}
	for _, fam := range []string{"ipv4", "ipv6"} {
		var name, ip, at string
		err := s.DB.QueryRowContext(ctx, `SELECT name, `+fam+`, COALESCE(updated_at, '') FROM hosts
			WHERE user_id = ? AND COALESCE(`+fam+`, '') <> ''
			ORDER BY (mode = 'detect') DESC, COALESCE(updated_at, '') DESC LIMIT 1`, u.ID).Scan(&name, &ip, &at)
		if err != nil {
			continue
		}
		ips[fam], ips[fam+"Host"] = ip, name
		if ips["updatedAt"] == "" {
			ips["updatedAt"] = at
		}
	}

	// Fourteen days of activity, including days with nothing so the chart has no gaps.
	since := time.Now().UTC().AddDate(0, 0, -(chartDays - 1))
	byDay := map[string]*dayCount{}
	chart := make([]dayCount, chartDays)
	for i := range chart {
		d := since.AddDate(0, 0, i).Format("2006-01-02")
		chart[i] = dayCount{Day: d}
		byDay[d] = &chart[i]
	}
	startOfWindow := since.Format("2006-01-02") + "T00:00:00.000Z"
	if rows, err := s.Q.EventCountsByDay(ctx, db.EventCountsByDayParams{UserID: sql64(u.ID), CreatedAt: startOfWindow}); err == nil {
		for _, row := range rows {
			c := byDay[row.Day]
			if c == nil {
				continue
			}
			switch row.Kind {
			case "record.updated":
				c.Updates = row.N
			case "ip.changed":
				c.Changes = row.N
			case "job.failed":
				c.Failed = row.N
			}
		}
	}
	cutoff := time.Now().UTC().Add(-24 * time.Hour).Format(timeFmt)
	var updates24h, failed24h int64
	s.DB.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(kind = 'record.updated'), 0), COALESCE(SUM(kind = 'job.failed'), 0)
		FROM events WHERE user_id = ? AND created_at >= ? AND kind IN ('record.updated', 'job.failed')`,
		u.ID, cutoff).Scan(&updates24h, &failed24h)

	writeJSON(w, http.StatusOK, map[string]any{
		"hosts":       nHosts,
		"credentials": nCreds,
		"records":     map[string]int64{"total": total, "ok": counts["ok"], "pending": counts["pending"], "error": counts["error"], "drifted": counts["drifted"]},
		"ips":         ips,
		"updates24h":  updates24h,
		"failed24h":   failed24h,
		"chart":       chart,
	})
}
