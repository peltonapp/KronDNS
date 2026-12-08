package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"sort"
	"strings"
)

// The paged list endpoints. Each one names its sort keys (mapped to fixed ORDER BY
// clauses) and the key:value filters it understands; the shared plumbing is in listing.go.

// ---- credentials ----------------------------------------------------------

var providerSorts = map[string]string{
	"name":      "p.name COLLATE NOCASE, p.id",
	"name-desc": "p.name COLLATE NOCASE DESC, p.id",
	"provider":  "p.kind, p.name COLLATE NOCASE, p.id",
	"newest":    "p.created_at DESC, p.id DESC",
}

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request, u db.User) {
	req := parseList(r, "name", providerSorts, "kind")
	q := query{sel: "p.id, p.kind, p.name, p.created_at", from: "providers p", order: providerSorts[req.Sort]}
	q.and("p.user_id = ?", u.ID)
	q.terms(req, "p.name", "p.kind")
	q.in(req, "kind", "LOWER(p.kind)", nil)
	scan := func(rows *sql.Rows) (providerJSON, error) { // credentials are never returned
		var p providerJSON
		err := rows.Scan(&p.ID, &p.Kind, &p.Name, &p.CreatedAt)
		return p, err
	}
	serveList[providerJSON, int64](w, r, s.DB, q, req, "p.id", scan, nil)
}

// ---- users and invites ----------------------------------------------------

var userSorts = map[string]string{
	"name":      "u.display_name COLLATE NOCASE, u.id",
	"name-desc": "u.display_name COLLATE NOCASE DESC, u.id",
	"role":      "CASE u.role WHEN 'admin' THEN 0 ELSE 1 END, u.display_name COLLATE NOCASE, u.id",
	"newest":    "u.created_at DESC, u.id DESC",
	"oldest":    "u.created_at, u.id",
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, me db.User) {
	req := parseList(r, "name", userSorts, "role")
	q := query{sel: "u.id, u.username, u.display_name, COALESCE(u.email, ''), u.role, u.created_at", from: "users u", order: userSorts[req.Sort]}
	q.terms(req, "u.username", "u.display_name", "u.email")
	q.in(req, "role", "u.role", map[string]string{"admin": "admin", "user": "user"})
	scan := func(rows *sql.Rows) (adminUserJSON, error) {
		var u adminUserJSON
		err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.CreatedAt)
		u.Self = u.ID == me.ID
		return u, err
	}
	// Bulk actions never include the signed-in admin, so "select all" must not either.
	others := q
	others.where = append(append([]string{}, q.where...), "u.id <> ?")
	others.args = append(append([]any{}, q.args...), me.ID)
	if req.IDs {
		q = others
	}
	serveList[adminUserJSON, int64](w, r, s.DB, q, req, "u.id", scan, func(p *pageJSON[adminUserJSON]) error {
		var n int
		if err := s.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM "+others.from+others.whereSQL(), others.args...).Scan(&n); err != nil {
			return err
		}
		p.Selectable = &n
		return nil
	})
}

var inviteSorts = map[string]string{
	"newest":   "i.id DESC",
	"oldest":   "i.id",
	"expiring": "i.expires_at, i.id",
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request, _ db.User) {
	req := parseList(r, "newest", inviteSorts, "role")
	q := query{sel: "i.id, COALESCE(i.email, ''), i.role, i.expires_at, i.created_at", from: "invites i", order: inviteSorts[req.Sort]}
	q.and("i.used_at IS NULL AND i.expires_at > ?", now())
	q.terms(req, "i.email")
	q.in(req, "role", "i.role", map[string]string{"admin": "admin", "user": "user"})
	scan := func(rows *sql.Rows) (inviteJSON, error) {
		var i inviteJSON
		err := rows.Scan(&i.ID, &i.Email, &i.Role, &i.ExpiresAt, &i.CreatedAt)
		return i, err
	}
	serveList[inviteJSON, int64](w, r, s.DB, q, req, "i.id", scan, nil)
}

// ---- API tokens -----------------------------------------------------------

var tokenSorts = map[string]string{
	"newest": "t.id DESC",
	"oldest": "t.id",
	"label":  "t.label COLLATE NOCASE, t.id",
	"used":   "COALESCE(t.last_used_at, '') DESC, t.id DESC",
}

func (s *Server) handleListAPITokens(w http.ResponseWriter, r *http.Request, u db.User) {
	req := parseList(r, "newest", tokenSorts, "status")
	q := query{
		sel:   "t.id, t.prefix, t.label, t.created_at, COALESCE(t.last_used_at, ''), t.revoked_at IS NOT NULL",
		from:  "api_tokens t",
		order: tokenSorts[req.Sort],
	}
	q.and("t.user_id = ?", u.ID)
	q.terms(req, "t.label", "t.prefix")
	if vals := req.Filters["status"]; len(vals) > 0 {
		var conds []string
		for _, v := range vals {
			switch v {
			case "active":
				conds = append(conds, "t.revoked_at IS NULL")
			case "revoked":
				conds = append(conds, "t.revoked_at IS NOT NULL")
			}
		}
		if len(conds) == 0 {
			conds = []string{"0"}
		}
		q.and("(" + strings.Join(conds, " OR ") + ")")
	}
	scan := func(rows *sql.Rows) (apiTokenJSON, error) {
		var t apiTokenJSON
		err := rows.Scan(&t.ID, &t.Prefix, &t.Label, &t.CreatedAt, &t.LastUsedAt, &t.Revoked)
		return t, err
	}
	// A revoked token stays in the list as history; there is nothing left to do to it, so
	// "select all" covers only the live ones.
	live := q
	live.where = append(append([]string{}, q.where...), "t.revoked_at IS NULL")
	if req.IDs {
		q = live
	}
	serveList[apiTokenJSON, int64](w, r, s.DB, q, req, "t.id", scan, func(p *pageJSON[apiTokenJSON]) error {
		var n int
		if err := s.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM "+live.from+live.whereSQL(), live.args...).Scan(&n); err != nil {
			return err
		}
		p.Selectable = &n
		return nil
	})
}

// ---- sessions -------------------------------------------------------------

var sessionSorts = map[string]string{
	"recent": "s.last_seen_at DESC, s.created_at DESC",
	"oldest": "s.created_at, s.last_seen_at",
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request, u db.User) {
	req := parseList(r, "recent", sessionSorts)
	q := query{
		sel:   "s.id_hash, COALESCE(s.public_id, ''), s.user_agent, s.ip, s.created_at, s.last_seen_at",
		from:  "sessions s",
		order: sessionSorts[req.Sort],
	}
	q.and("s.user_id = ? AND s.expires_at > ?", u.ID, now())
	q.terms(req, "s.user_agent", "s.ip")
	cur := s.currentHash(r)
	scan := func(rows *sql.Rows) (sessionJSON, error) {
		var x sessionJSON
		var hash []byte
		err := rows.Scan(&hash, &x.ID, &x.UserAgent, &x.IP, &x.CreatedAt, &x.LastSeenAt)
		x.Current = bytes.Equal(hash, cur)
		return x, err
	}
	serveList[sessionJSON, string](w, r, s.DB, q, req, "COALESCE(s.public_id, '')", scan, nil)
}

// ---- activity -------------------------------------------------------------

var activitySorts = map[string]string{
	"newest": "e.id DESC",
	"oldest": "e.id",
}

var activityKinds = map[string]string{
	"updated": "record.updated", "record.updated": "record.updated",
	"changed": "ip.changed", "ip.changed": "ip.changed",
	"failed": "job.failed", "job.failed": "job.failed",
}

func (s *Server) handleListActivity(w http.ResponseWriter, r *http.Request, u db.User) {
	req := parseList(r, "newest", activitySorts, "kind")
	q := query{sel: "e.id, e.kind, e.payload, e.created_at", from: "events e", order: activitySorts[req.Sort]}
	q.and(eventsVisibleTo(u.ID))
	q.terms(req, "e.kind", "e.payload")
	q.in(req, "kind", "e.kind", activityKinds)
	scan := func(rows *sql.Rows) (activityJSON, error) {
		var a activityJSON
		var payload string
		err := rows.Scan(&a.ID, &a.Kind, &payload, &a.CreatedAt)
		a.Payload = json.RawMessage(payload)
		return a, err
	}
	serveList[activityJSON, int64](w, r, s.DB, q, req, "e.id", scan, nil)
}

// ---- backups --------------------------------------------------------------

func (s *Server) filterBackups(items []backup.Info, req listReq) []backup.Info {
	kinds := map[string]bool{}
	for _, k := range req.Filters["kind"] {
		kinds[k] = true
	}
	out := make([]backup.Info, 0, len(items))
	for _, b := range items {
		if len(kinds) > 0 && !kinds[strings.ToLower(b.Kind)] {
			continue
		}
		if !matchAll(req.Terms, b.Name, b.Kind, b.Version) {
			continue
		}
		out = append(out, b)
	}
	switch req.Sort {
	case "oldest":
		sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	case "largest":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	default:
		sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	}
	return out
}

var backupSorts = map[string]string{"newest": "", "oldest": "", "largest": ""}
