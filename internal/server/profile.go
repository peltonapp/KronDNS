package server

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
)

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Gravatar    bool   `json:"gravatar"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Email = strings.TrimSpace(req.Email)
	if req.DisplayName == "" {
		req.DisplayName = u.Username
	}
	if err := validDisplayName(req.DisplayName); err != nil {
		fieldError(w, "displayName", err.Error())
		return
	}
	if req.Email != "" {
		if err := validEmail(req.Email); err != nil {
			fieldError(w, "email", err.Error())
			return
		}
	}
	if req.Gravatar && req.Email == "" {
		fieldError(w, "gravatar", "Gravatar needs an email address")
		return
	}
	avatar := "initials"
	if req.Gravatar {
		avatar = "gravatar"
	}
	updated, err := s.Q.UpdateUserProfile(r.Context(), db.UpdateUserProfileParams{
		DisplayName: req.DisplayName, Email: sql.NullString{String: req.Email, Valid: req.Email != ""},
		AvatarSource: avatar, ID: u.ID,
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fieldError(w, "email", "that email is already in use")
			return
		}
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	// The cached image belongs to the old email.
	s.Q.DeleteAvatarCache(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, toUserJSON(updated))
}

func (s *Server) handleSetTheme(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		Theme string `json:"theme"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Theme != "auto" && req.Theme != "light" && req.Theme != "dark" {
		fieldError(w, "theme", "choose auto, light or dark")
		return
	}
	if err := s.Q.SetUserTheme(r.Context(), db.SetUserThemeParams{Theme: req.Theme, ID: u.ID}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	u.Theme = req.Theme
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decode(w, r, &req) {
		return
	}
	key := "pw|" + u.Username
	if s.loginPair.Blocked(key) {
		apiError(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	if ok, _ := secrets.VerifyPassword(req.Current, u.PasswordHash); !ok {
		s.loginPair.Fail(key)
		fieldError(w, "current", "current password is wrong")
		return
	}
	if err := validPassword(req.New); err != nil {
		fieldError(w, "new", err.Error())
		return
	}
	hash, err := secrets.HashPassword(req.New)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not hash password")
		return
	}
	if err := s.Q.UpdateUserPassword(r.Context(), db.UpdateUserPasswordParams{PasswordHash: hash, ID: u.ID}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	// Sign out every other device.
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.Q.DeleteOtherSessions(r.Context(), db.DeleteOtherSessionsParams{UserID: u.ID, IDHash: auth.HashToken(c.Value)})
	}
	s.loginPair.Reset(key)
	s.audit(r, u, "auth.password_changed", "user", u.Username, 0, nil)
	w.WriteHeader(http.StatusNoContent)
}
