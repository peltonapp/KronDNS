package server

import (
	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"strings"
)

// ---- push tokens ----------------------------------------------------------

type tokenJSON struct {
	ID         int64  `json:"id"`
	Prefix     string `json:"prefix"`
	Label      string `json:"label"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
	Revoked    bool   `json:"revoked"`
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if _, _, ok := s.needHost(w, r, u, hid, roleEditor); !ok {
		return
	}
	rows, _ := s.Q.ListHostTokens(r.Context(), hid)
	out := make([]tokenJSON, 0, len(rows))
	for _, t := range rows {
		out = append(out, tokenJSON{t.ID, t.Prefix, t.Label, t.LastUsedAt.String, t.RevokedAt.Valid})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, u db.User) {
	hid, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	h, _, ok := s.needHost(w, r, u, hid, roleEditor)
	if !ok {
		return
	}
	var req struct{ Label string }
	if !decode(w, r, &req) {
		return
	}
	prefix, secret, hash := auth.NewHostToken()
	t, err := s.Q.CreateHostToken(r.Context(), db.CreateHostTokenParams{
		HostID: hid, Prefix: prefix, TokenHash: hash, Label: strings.TrimSpace(req.Label),
	})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.audit(r, u, "host.token_create", "host", h.Name, h.ID, map[string]any{"token": prefix, "label": strings.TrimSpace(req.Label)})
	// The secret is only ever shown here.
	writeJSON(w, http.StatusCreated, map[string]any{"id": t.ID, "prefix": prefix, "token": prefix + "." + secret})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	hid, err := s.Q.GetHostTokenHost(r.Context(), id)
	if err != nil {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	h, _, ok := s.needHost(w, r, u, hid, roleEditor)
	if !ok {
		return
	}
	if n, _ := s.Q.RevokeHostTokenByID(r.Context(), id); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	s.audit(r, u, "host.token_revoke", "host", h.Name, h.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}
