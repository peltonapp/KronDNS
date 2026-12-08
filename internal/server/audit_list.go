package server

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/peltonapp/krondns/internal/store/db"
)

type auditJSON struct {
	ID         int64           `json:"id"`
	At         string          `json:"at"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`
	TargetType string          `json:"targetType"`
	Target     string          `json:"target"`
	HostID     int64           `json:"hostId,omitempty"`
	Detail     json.RawMessage `json:"detail"`
	IP         string          `json:"ip,omitempty"`
}

var auditSorts = map[string]string{"newest": "a.id DESC", "oldest": "a.id"}

const auditCols = "a.id, a.at, a.actor, a.action, a.target_type, a.target, COALESCE(a.host_id, 0), a.detail, a.ip"

// auditQuery builds the search over the log. scope narrows it to what the person may see.
func auditQuery(req listReq, scope string, args ...any) query {
	q := query{sel: auditCols, from: "audit_log a", order: auditSorts[req.Sort]}
	q.and(scope, args...)
	q.terms(req, "a.actor", "a.action", "a.target", "a.detail", "a.ip")
	// action:host matches host.create, host.delete, ...; action:host.share matches just that.
	if vals := req.Filters["action"]; len(vals) > 0 {
		var ors []string
		var a []any
		for _, v := range vals {
			ors = append(ors, `(LOWER(a.action) = ? OR LOWER(a.action) LIKE ? ESCAPE '\')`)
			a = append(a, v, like(v)[1:len(like(v))-1]+".%")
		}
		q.and("("+strings.Join(ors, " OR ")+")", a...)
	}
	q.in(req, "actor", "LOWER(a.actor)", nil)
	q.in(req, "type", "LOWER(a.target_type)", nil)
	q.in(req, "ip", "a.ip", nil)
	return q
}

var auditKeys = []string{"actor", "action", "type", "ip"}

func scanAudit(rows *sql.Rows) (auditJSON, error) {
	var a auditJSON
	var detail string
	err := rows.Scan(&a.ID, &a.At, &a.Actor, &a.Action, &a.TargetType, &a.Target, &a.HostID, &detail, &a.IP)
	a.Detail = json.RawMessage(detail)
	return a, err
}

// handleListAudit is the log: everything for an administrator, and for everyone else only
// their own sign-in and security events.
func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request, u db.User) {
	req := parseList(r, "newest", auditSorts, auditKeys...)
	scope, args := "1 = 1", []any{}
	if u.Role != "admin" || r.URL.Path == "/api/audit/mine" {
		scope, args = "a.actor_id = ? AND a.action LIKE 'auth.%'", []any{u.ID}
	}
	serveList[auditJSON, int64](w, r, s.DB, auditQuery(req, scope, args...), req, "a.id", scanAudit, nil)
}

// handleHostAudit is the history of one host, for everyone who can see it.
func (s *Server) handleHostAudit(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if _, _, ok := s.needHost(w, r, u, hid, roleViewer); !ok {
		return
	}
	req := parseList(r, "newest", auditSorts, auditKeys...)
	serveList[auditJSON, int64](w, r, s.DB, auditQuery(req, "a.host_id = ?", hid), req, "a.id", scanAudit, nil)
}

const maxExport = 100000

// handleExportAudit streams the log (with the same search) as CSV, for an archive or a spreadsheet.
func (s *Server) handleExportAudit(w http.ResponseWriter, r *http.Request, _ db.User) {
	req := parseList(r, "newest", auditSorts, auditKeys...)
	q := auditQuery(req, "1 = 1")
	rows, err := s.DB.QueryContext(r.Context(), "SELECT "+q.sel+" FROM "+q.from+q.whereSQL()+" ORDER BY "+q.order+" LIMIT "+strconv.Itoa(maxExport), q.args...)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="krondns-audit-`+time.Now().UTC().Format("20060102")+`.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"time", "actor", "action", "target type", "target", "details", "ip"})
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			return
		}
		cw.Write([]string{a.At, csvSafe(a.Actor), a.Action, a.TargetType, csvSafe(a.Target), csvSafe(string(a.Detail)), a.IP})
	}
	cw.Flush()
}

// csvSafe stops a spreadsheet from running text that starts like a formula: names in the
// log come from people, and a name such as =HYPERLINK(...) must stay text.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ---- retention ------------------------------------------------------------

const defaultAuditKeep = 365 // days

type auditSettings struct {
	KeepDays int `json:"keepDays"` // 0 keeps everything
}

func loadAuditSettings(ctx context.Context, q *db.Queries) auditSettings {
	cfg := auditSettings{KeepDays: defaultAuditKeep}
	if raw, err := q.GetSetting(ctx, "audit"); err == nil {
		json.Unmarshal([]byte(raw), &cfg)
	}
	return cfg
}

// RunAuditCleanup deletes entries older than the retention setting, once at start and then
// every day, until ctx ends.
func RunAuditCleanup(ctx context.Context, q *db.Queries) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		if n, err := PruneAudit(ctx, q, loadAuditSettings(ctx, q).KeepDays); err != nil {
			slog.Warn("audit log clean-up", "err", err)
		} else if n > 0 {
			slog.Info("audit log clean-up", "removed", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) handleGetAuditSettings(w http.ResponseWriter, r *http.Request, _ db.User) {
	writeJSON(w, http.StatusOK, loadAuditSettings(r.Context(), s.Q))
}

func (s *Server) handlePutAuditSettings(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req auditSettings
	if !decode(w, r, &req) {
		return
	}
	if req.KeepDays != 0 && (req.KeepDays < 30 || req.KeepDays > 3650) {
		fieldError(w, "keepDays", "keep it for 30 to 3650 days, or 0 to keep everything")
		return
	}
	b, _ := json.Marshal(req)
	if err := s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: "audit", Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, req)
}
