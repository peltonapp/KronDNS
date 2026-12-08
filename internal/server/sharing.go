package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/peltonapp/krondns/internal/store/db"
)

type memberJSON struct {
	UserID      int64  `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	Since       string `json:"since,omitempty"`
}

// handleListMembers shows who a host belongs to and is shared with. Anyone who can see the
// host can see this: working on a host together includes knowing who else is.
func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	h, role, ok := s.needHost(w, r, u, hid, roleViewer)
	if !ok {
		return
	}
	owner, err := s.Q.GetUser(r.Context(), h.UserID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	rows, err := s.Q.ListMembers(r.Context(), hid)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	members := []memberJSON{{UserID: owner.ID, Username: owner.Username, DisplayName: owner.DisplayName, Role: "owner"}}
	for _, m := range rows {
		members = append(members, memberJSON{m.UserID, m.Username, m.DisplayName, m.Role, m.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"role": role.String(), "members": members})
}

// handleSetMember shares a host with an account, or changes the role it has. Owner only.
func (s *Server) handleSetMember(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	h, _, ok := s.needHost(w, r, u, hid, roleOwner)
	if !ok {
		return
	}
	var req struct{ User, Role string }
	if !decode(w, r, &req) {
		return
	}
	role := parseRole(req.Role)
	if role == roleNone {
		fieldError(w, "role", "choose viewer or editor")
		return
	}
	login := strings.TrimSpace(req.User)
	if login == "" {
		fieldError(w, "user", "enter a username or email address")
		return
	}
	target, err := s.Q.GetUserByLogin(r.Context(), login)
	if err != nil {
		fieldError(w, "user", "no account with that username or email")
		return
	}
	if target.ID == h.UserID {
		fieldError(w, "user", "that account already owns this host")
		return
	}
	if err := s.Q.SetMember(r.Context(), db.SetMemberParams{HostID: hid, UserID: target.ID, Role: role.String(), AddedBy: sql64(u.ID)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.audit(r, u, "host.share", "host", h.Name, hid, map[string]any{"with": target.Username, "role": role.String()})
	writeJSON(w, http.StatusOK, memberJSON{target.ID, target.Username, target.DisplayName, role.String(), ""})
}

// handleRemoveMember stops sharing a host with an account. The owner can remove anyone,
// and anyone can remove themselves ("leave").
func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	uid, err := strconv.ParseInt(r.PathValue("userId"), 10, 64)
	if !ok || err != nil {
		writeError(w, r, http.StatusNotFound)
		return
	}
	min := roleOwner
	if uid == u.ID {
		min = roleViewer
	}
	h, _, ok := s.needHost(w, r, u, hid, min)
	if !ok {
		return
	}
	if n, _ := s.Q.RemoveMember(r.Context(), db.RemoveMemberParams{HostID: hid, UserID: uid}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	who := ""
	if t, err := s.Q.GetUser(r.Context(), uid); err == nil {
		who = t.Username
	}
	s.audit(r, u, "host.unshare", "host", h.Name, hid, map[string]any{"from": who})
	w.WriteHeader(http.StatusNoContent)
}
