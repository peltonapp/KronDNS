package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/peltonapp/krondns/internal/store/db"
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
	// Everything here covers the hosts the person owns and those shared with them.
	var nHosts int64
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM hosts h WHERE "+hostsVisibleTo(u.ID)).Scan(&nHosts); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}

	nCreds, _ := s.Q.CountProviders(ctx, u.ID)
	counts := map[string]int64{"ok": 0, "pending": 0, "error": 0, "drifted": 0}
	var total int64
	if rows, err := s.DB.QueryContext(ctx, `SELECT r.status, COUNT(*) FROM records r JOIN hosts h ON h.id = r.host_id
		WHERE `+hostsVisibleTo(u.ID)+` GROUP BY r.status`); err == nil {
		for rows.Next() {
			var status string
			var n int64
			if rows.Scan(&status, &n) == nil {
				counts[status] = n
				total += n
			}
		}
		rows.Close()
	}

	// "Current IP": the most recently updated address, preferring hosts that
	// detect it themselves (that is this server's own public address).
	ips := map[string]string{}
	for _, fam := range []string{"ipv4", "ipv6"} {
		var name, ip, at string
		err := s.DB.QueryRowContext(ctx, `SELECT h.name, h.`+fam+`, COALESCE(h.updated_at, '') FROM hosts h
			WHERE `+hostsVisibleTo(u.ID)+` AND COALESCE(h.`+fam+`, '') <> ''
			ORDER BY (h.mode = 'detect' AND h.user_id = `+strconv.FormatInt(u.ID, 10)+`) DESC, COALESCE(h.updated_at, '') DESC LIMIT 1`).Scan(&name, &ip, &at)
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
	if rows, err := s.DB.QueryContext(ctx, `SELECT substr(e.created_at, 1, 10), e.kind, COUNT(*) FROM events e
		WHERE `+eventsVisibleTo(u.ID)+` AND e.created_at >= ? AND e.kind IN ('record.updated', 'ip.changed', 'job.failed')
		GROUP BY 1, 2`, startOfWindow); err == nil {
		for rows.Next() {
			var day, kind string
			var n int64
			if rows.Scan(&day, &kind, &n) != nil {
				continue
			}
			c := byDay[day]
			if c == nil {
				continue
			}
			switch kind {
			case "record.updated":
				c.Updates = n
			case "ip.changed":
				c.Changes = n
			case "job.failed":
				c.Failed = n
			}
		}
		rows.Close()
	}
	cutoff := time.Now().UTC().Add(-24 * time.Hour).Format(timeFmt)
	var updates24h, failed24h int64
	s.DB.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(e.kind = 'record.updated'), 0), COALESCE(SUM(e.kind = 'job.failed'), 0)
		FROM events e WHERE `+eventsVisibleTo(u.ID)+` AND e.created_at >= ? AND e.kind IN ('record.updated', 'job.failed')`,
		cutoff).Scan(&updates24h, &failed24h)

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
