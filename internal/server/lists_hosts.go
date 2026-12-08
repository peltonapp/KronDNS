package server

import (
	"database/sql"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"strconv"
	"strings"
)

// ---- hosts ----------------------------------------------------------------

type hostRecJSON struct {
	ID           int64  `json:"id"`
	ProviderID   int64  `json:"providerId"`
	Provider     string `json:"provider"`
	Type         string `json:"type"`
	TTL          int64  `json:"ttl"`
	Status       string `json:"status"`
	AppliedValue string `json:"appliedValue,omitempty"`
	LastError    string `json:"lastError,omitempty"`
}

type hostItemJSON struct {
	hostJSON
	// Role is what the signed-in person may do with it: owner, editor or viewer.
	Role string `json:"role"`
	// Owner is the account that added the host and owns it: its name, id and the version of its
	// profile picture (the picture is /api/avatar/<ownerId>?v=<ownerAvatar>).
	Owner       string `json:"owner"`
	OwnerID     int64  `json:"ownerId"`
	OwnerAvatar string `json:"ownerAvatar"`
	// Shared counts the other accounts it is shared with (shown to the owner).
	Shared  int           `json:"shared,omitempty"`
	Records []hostRecJSON `json:"records"`
}

const hostSeverity = `CASE
  WHEN EXISTS (SELECT 1 FROM records r WHERE r.host_id = h.id AND r.status = 'error') THEN 3
  WHEN EXISTS (SELECT 1 FROM records r WHERE r.host_id = h.id AND r.status <> 'ok') THEN 2
  WHEN EXISTS (SELECT 1 FROM records r WHERE r.host_id = h.id) THEN 1 ELSE 0 END`

var hostSorts = map[string]string{
	"name":      "h.name COLLATE NOCASE, h.id",
	"name-desc": "h.name COLLATE NOCASE DESC, h.id",
	"problems":  hostSeverity + " DESC, h.name COLLATE NOCASE, h.id",
	"updated":   "COALESCE(h.updated_at, '') DESC, h.name COLLATE NOCASE, h.id",
	"mode":      "CASE h.mode WHEN 'detect' THEN 0 ELSE 1 END, h.name COLLATE NOCASE, h.id",
}

func (s *Server) hostQuery(u db.User, req listReq) query {
	me := strconv.FormatInt(u.ID, 10)
	role := `CASE WHEN h.user_id = ` + me + ` THEN 'owner' ELSE (SELECT m.role FROM host_members m WHERE m.host_id = h.id AND m.user_id = ` + me + `) END`
	q := query{
		sel: "h.id, h.name, h.mode, h.ipv4, h.ipv6, h.updated_at, " + role + ", " +
			"(SELECT o.display_name FROM users o WHERE o.id = h.user_id), h.user_id, (SELECT o.avatar_source FROM users o WHERE o.id = h.user_id), " +
			"CASE WHEN h.user_id = " + me + " THEN (SELECT COUNT(*) FROM host_members m WHERE m.host_id = h.id) ELSE 0 END",
		from:  "hosts h",
		order: hostSorts[req.Sort],
	}
	q.and(hostsVisibleTo(u.ID))
	q.in(req, "role", "("+role+")", map[string]string{"owner": "owner", "editor": "editor", "viewer": "viewer"})
	for _, t := range req.Terms {
		l := like(t)
		q.and(`(h.name LIKE ? ESCAPE '\' OR h.ipv4 LIKE ? ESCAPE '\' OR h.ipv6 LIKE ? ESCAPE '\' OR EXISTS (
			SELECT 1 FROM records r JOIN providers p ON p.id = r.provider_id
			WHERE r.host_id = h.id AND p.name LIKE ? ESCAPE '\'))`, l, l, l, l)
	}
	q.in(req, "mode", "h.mode", map[string]string{"detect": "detect", "push": "push"})
	existsRec := func(key, col string, allowed map[string]string) {
		var sub query
		sub.in(req, key, col, allowed)
		if len(sub.where) > 0 {
			q.and("EXISTS (SELECT 1 FROM records r WHERE r.host_id = h.id AND "+sub.where[0]+")", sub.args...)
		}
	}
	existsRec("status", "r.status", map[string]string{"ok": "ok", "pending": "pending", "error": "error", "failed": "error", "drifted": "drifted"})
	existsRec("type", "r.type", map[string]string{"a": "A", "aaaa": "AAAA", "ipv4": "A", "ipv6": "AAAA"})
	if vals := req.Filters["provider"]; len(vals) > 0 {
		var ors []string
		var args []any
		for _, v := range vals {
			ors = append(ors, "(LOWER(p.kind) = ? OR LOWER(p.name) = ?)")
			args = append(args, v, v)
		}
		q.and("EXISTS (SELECT 1 FROM records r JOIN providers p ON p.id = r.provider_id WHERE r.host_id = h.id AND ("+
			strings.Join(ors, " OR ")+"))", args...)
	}
	return q
}

func (s *Server) handleListHosts(w http.ResponseWriter, r *http.Request, u db.User) {
	req := parseList(r, "name", hostSorts, "mode", "status", "type", "provider", "role")
	scan := func(rows *sql.Rows) (hostItemJSON, error) {
		var h db.Host
		it := hostItemJSON{Records: []hostRecJSON{}}
		err := rows.Scan(&h.ID, &h.Name, &h.Mode, &h.Ipv4, &h.Ipv6, &h.UpdatedAt, &it.Role, &it.Owner, &it.OwnerID, &it.OwnerAvatar, &it.Shared)
		it.hostJSON = toHostJSON(h)
		return it, err
	}
	serveList[hostItemJSON, int64](w, r, s.DB, s.hostQuery(u, req), req, "h.id", scan, func(p *pageJSON[hostItemJSON]) error {
		return s.attachRecords(r, p.Items)
	})
}

// attachRecords loads the records of the hosts on a page in one query.
func (s *Server) attachRecords(r *http.Request, hosts []hostItemJSON) error {
	if len(hosts) == 0 {
		return nil
	}
	at := make(map[int64]*hostItemJSON, len(hosts))
	// Which credential a host uses is the owner's business: people it is shared with see the record, not that.
	hide := func(h *hostItemJSON) bool { return h.Role != "owner" }
	ph := make([]string, len(hosts))
	args := make([]any, len(hosts))
	for i := range hosts {
		at[hosts[i].ID] = &hosts[i]
		ph[i], args[i] = "?", hosts[i].ID
	}
	rows, err := s.DB.QueryContext(r.Context(), `SELECT r.host_id, r.id, r.provider_id, p.name, r.type, r.ttl, r.status,
		COALESCE(r.applied_value, ''), COALESCE(r.last_error, '')
		FROM records r JOIN providers p ON p.id = r.provider_id
		WHERE r.host_id IN (`+strings.Join(ph, ",")+`) ORDER BY r.name, r.type`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var hid int64
		var rec hostRecJSON
		if err := rows.Scan(&hid, &rec.ID, &rec.ProviderID, &rec.Provider, &rec.Type, &rec.TTL, &rec.Status, &rec.AppliedValue, &rec.LastError); err != nil {
			return err
		}
		if hide(at[hid]) {
			rec.ProviderID, rec.Provider = 0, ""
		}
		at[hid].Records = append(at[hid].Records, rec)
	}
	return rows.Err()
}
