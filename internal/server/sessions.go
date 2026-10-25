package server

import (
	"bytes"
	"net/http"

	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

type sessionJSON struct {
	ID         string `json:"id"`
	UserAgent  string `json:"userAgent"`
	IP         string `json:"ip"`
	CreatedAt  string `json:"createdAt"`
	LastSeenAt string `json:"lastSeenAt"`
	Current    bool   `json:"current"`
}

func (s *Server) currentHash(r *http.Request) []byte {
	if c, err := r.Cookie(sessionCookie); err == nil {
		return auth.HashToken(c.Value)
	}
	return nil
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request, u db.User) {
	rows, err := s.Q.ListSessions(r.Context(), db.ListSessionsParams{UserID: u.ID, ExpiresAt: now()})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	cur := s.currentHash(r)
	out := make([]sessionJSON, 0, len(rows))
	for _, row := range rows {
		out = append(out, sessionJSON{row.PublicID.String, row.UserAgent, row.Ip, row.CreatedAt, row.LastSeenAt, bytes.Equal(row.IDHash, cur)})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRevokeSession signs out one session. Revoking the current one is allowed
// and behaves like a normal sign out.
func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request, u db.User) {
	id := r.PathValue("id")
	rows, _ := s.Q.ListSessions(r.Context(), db.ListSessionsParams{UserID: u.ID, ExpiresAt: now()})
	isCurrent := false
	for _, row := range rows {
		if row.PublicID.String == id && bytes.Equal(row.IDHash, s.currentHash(r)) {
			isCurrent = true
		}
	}
	n, err := s.Q.DeleteSessionByPublicID(r.Context(), db.DeleteSessionByPublicIDParams{PublicID: sqlNull(id), UserID: u.ID})
	if err != nil || n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	if isCurrent {
		clearSessionCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRevokeOtherSessions(w http.ResponseWriter, r *http.Request, u db.User) {
	if err := s.Q.DeleteOtherSessions(r.Context(), db.DeleteOtherSessionsParams{UserID: u.ID, IDHash: s.currentHash(r)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRevokeAllSessions(w http.ResponseWriter, r *http.Request, u db.User) {
	if err := s.Q.DeleteAllSessions(r.Context(), u.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}
