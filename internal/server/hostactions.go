package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/TRC-Loop/krondns/internal/store/db"
)

// userHosts returns the signed-in user's hosts, restricted to ids when given. Ids that
// are not theirs are simply not returned, so nothing can be learned about other users.
func (s *Server) userHosts(ctx context.Context, u db.User, ids []int64) ([]db.Host, error) {
	if len(ids) == 0 {
		return s.Q.ListHosts(ctx, u.ID)
	}
	ph := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, u.ID)
	for i, id := range ids {
		ph[i] = "?"
		args = append(args, id)
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id FROM hosts WHERE user_id = ? AND id IN ("+strings.Join(ph, ",")+") ORDER BY name", args...)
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
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

// limitedAction allows one "do it now" action per user every few seconds.
func (s *Server) limitedAction(w http.ResponseWriter, u db.User, what string) bool {
	key := what + "|" + strconv.FormatInt(u.ID, 10)
	if s.triggerRL.Blocked(key) {
		w.Header().Set("Retry-After", "5")
		apiError(w, http.StatusTooManyRequests, "that ran a moment ago, try again in a few seconds")
		return false
	}
	s.triggerRL.Fail(key)
	return true
}

// maxBulk is how many hosts one bulk request may name ("select all" can pick many more).
const maxBulk = 5000

// handleSyncHosts is the "Update now" button: find the public address again and make
// the given hosts (or all of them, when no ids are sent) match at their providers.
func (s *Server) handleSyncHosts(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.IDs) > maxBulk {
		apiError(w, http.StatusBadRequest, "too many hosts at once")
		return
	}
	targets, err := s.userHosts(r.Context(), u, req.IDs)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	if len(targets) == 0 {
		apiError(w, http.StatusNotFound, "no matching hosts")
		return
	}
	if !s.limitedAction(w, u, "sync") {
		return
	}
	resp := s.syncHosts(r.Context(), targets, true)
	resp["missing"] = len(req.IDs) - len(targets)
	if len(req.IDs) == 0 {
		resp["missing"] = 0
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleRecheckIP looks up the public address again right now. Hosts in auto-detect mode
// get the result, exactly as in the regular check, and records change only if it differs.
func (s *Server) handleRecheckIP(w http.ResponseWriter, r *http.Request, u db.User) {
	if !s.limitedAction(w, u, "recheck") {
		return
	}
	hosts, err := s.userHosts(r.Context(), u, nil)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	var detectHosts []db.Host
	for _, h := range hosts {
		if h.Mode == "detect" {
			detectHosts = append(detectHosts, h)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := s.detect(ctx, detectHosts, true)
	if err != nil {
		apiError(w, http.StatusBadGateway, "could not find your public address: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ipv4": addrString(res.V4.String()), "ipv6": addrString(res.V6.String()), "hosts": len(detectHosts),
	})
}

// handleBulkDeleteHosts removes several hosts in one request.
func (s *Server) handleBulkDeleteHosts(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > maxBulk {
		apiError(w, http.StatusBadRequest, "choose between 1 and 5000 hosts")
		return
	}
	deleted := 0
	for _, id := range req.IDs {
		if n, _ := s.Q.DeleteHost(r.Context(), db.DeleteHostParams{ID: id, UserID: u.ID}); n > 0 {
			deleted++
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": deleted, "requested": len(req.IDs)})
}
