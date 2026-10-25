package server

import (
	"encoding/json"
	"net/http"
	"sort"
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
	hosts, _ := s.Q.ListHosts(ctx, u.ID)
	sort.SliceStable(hosts, func(i, j int) bool {
		if (hosts[i].Mode == "detect") != (hosts[j].Mode == "detect") {
			return hosts[i].Mode == "detect"
		}
		return hosts[i].UpdatedAt.String > hosts[j].UpdatedAt.String
	})
	ips := map[string]string{}
	for _, h := range hosts {
		if ips["ipv4"] == "" && h.Ipv4.String != "" {
			ips["ipv4"], ips["ipv4Host"], ips["updatedAt"] = h.Ipv4.String, h.Name, h.UpdatedAt.String
		}
		if ips["ipv6"] == "" && h.Ipv6.String != "" {
			ips["ipv6"], ips["ipv6Host"] = h.Ipv6.String, h.Name
			if ips["updatedAt"] == "" {
				ips["updatedAt"] = h.UpdatedAt.String
			}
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
	var updates24h, failed24h int64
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
	recent, _ := s.Q.ListRecentEvents(ctx, db.ListRecentEventsParams{UserID: sql64(u.ID), Limit: 12})
	activity := make([]activityJSON, 0, len(recent))
	for _, e := range recent {
		activity = append(activity, activityJSON{e.ID, e.Kind, json.RawMessage(e.Payload), e.CreatedAt})
	}
	// 24 h totals come from a bounded window of recent events.
	if all, err := s.Q.ListRecentEvents(ctx, db.ListRecentEventsParams{UserID: sql64(u.ID), Limit: 1000}); err == nil {
		for _, e := range all {
			if e.CreatedAt < cutoff {
				break
			}
			switch e.Kind {
			case "record.updated":
				updates24h++
			case "job.failed":
				failed24h++
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"hosts":       nHosts,
		"credentials": nCreds,
		"records":     map[string]int64{"total": total, "ok": counts["ok"], "pending": counts["pending"], "error": counts["error"], "drifted": counts["drifted"]},
		"ips":         ips,
		"updates24h":  updates24h,
		"failed24h":   failed24h,
		"chart":       chart,
		"activity":    activity,
	})
}
