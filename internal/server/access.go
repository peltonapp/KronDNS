package server

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/peltonapp/krondns/internal/store/db"
)

// A host belongs to one account (its owner) and can be shared with others. What a person
// may do with a host depends on their role on it:
//
//	viewer  see the host, its records, its status and its history
//	editor  also update it now and manage its push tokens
//	owner   also delete it, share it and change its records
//
// Being an instance administrator gives no access to other people's hosts.
type hostRole int

const (
	roleNone hostRole = iota
	roleViewer
	roleEditor
	roleOwner
)

func (r hostRole) String() string {
	return [...]string{"", "viewer", "editor", "owner"}[r]
}

func parseRole(s string) hostRole {
	switch s {
	case "viewer":
		return roleViewer
	case "editor":
		return roleEditor
	}
	return roleNone
}

// roleOn is the person's role on a host.
func (s *Server) roleOn(ctx context.Context, u db.User, h db.Host) hostRole {
	if h.UserID == u.ID {
		return roleOwner
	}
	r, err := s.Q.GetMemberRole(ctx, db.GetMemberRoleParams{HostID: h.ID, UserID: u.ID})
	if err != nil {
		return roleNone
	}
	return parseRole(r)
}

// needHost loads a host and checks the person has at least min on it. A host they cannot
// see at all is a 404, so ids of other people's hosts reveal nothing; a viewer who tries
// to do more is told so.
func (s *Server) needHost(w http.ResponseWriter, r *http.Request, u db.User, id int64, min hostRole) (db.Host, hostRole, bool) {
	h, err := s.Q.GetHost(r.Context(), id)
	if err != nil {
		apiError(w, http.StatusNotFound, "not found")
		return db.Host{}, roleNone, false
	}
	role := s.roleOn(r.Context(), u, h)
	if role == roleNone {
		apiError(w, http.StatusNotFound, "not found")
		return db.Host{}, roleNone, false
	}
	if role < min {
		apiError(w, http.StatusForbidden, "you only have "+role.String()+" access to this host")
		return db.Host{}, role, false
	}
	return h, role, true
}

// SQL for "hosts this person may see" and "hosts this person may change". uid is a number
// read from the database, so it is written into the text rather than bound.
func hostsVisibleTo(uid int64) string {
	return "(h.user_id = " + strconv.FormatInt(uid, 10) + " OR EXISTS (SELECT 1 FROM host_members m WHERE m.host_id = h.id AND m.user_id = " + strconv.FormatInt(uid, 10) + "))"
}

func hostsEditableBy(uid int64) string {
	return "(h.user_id = " + strconv.FormatInt(uid, 10) + " OR EXISTS (SELECT 1 FROM host_members m WHERE m.host_id = h.id AND m.user_id = " + strconv.FormatInt(uid, 10) + " AND m.role = 'editor'))"
}

// eventsVisibleTo covers the person's own events and the events of hosts shared with them.
func eventsVisibleTo(uid int64) string {
	return "(e.user_id = " + strconv.FormatInt(uid, 10) + " OR e.host_id IN (SELECT m.host_id FROM host_members m WHERE m.user_id = " + strconv.FormatInt(uid, 10) + "))"
}

// editableHosts lists the hosts the person may update, restricted to ids when given.
func (s *Server) editableHosts(ctx context.Context, u db.User, ids []int64) ([]db.Host, error) {
	q := "SELECT h.id FROM hosts h WHERE " + hostsEditableBy(u.ID)
	var args []any
	if len(ids) > 0 {
		ph := make([]string, len(ids))
		for i, id := range ids {
			ph[i] = "?"
			args = append(args, id)
		}
		q += " AND h.id IN (" + strings.Join(ph, ",") + ")"
	}
	rows, err := s.DB.QueryContext(ctx, q+" ORDER BY h.name COLLATE NOCASE", args...)
	if err != nil {
		return nil, err
	}
	// The database has a single connection: read every id before asking for the hosts.
	var found []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		found = append(found, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]db.Host, 0, len(found))
	for _, id := range found {
		h, err := s.Q.GetHost(ctx, id)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if err == nil {
			out = append(out, h)
		}
	}
	return out, nil
}
