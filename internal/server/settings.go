package server

import (
	"encoding/json"
	"net/http"

	"github.com/TRC-Loop/krondns/internal/store/db"
)

func (s *Server) requireAdmin(h func(http.ResponseWriter, *http.Request, db.User)) http.HandlerFunc {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request, u db.User) {
		if u.Role != "admin" {
			apiError(w, http.StatusForbidden, "admin only")
			return
		}
		h(w, r, u)
	})
}

type instanceSettings struct {
	Name        string `json:"name"`
	PublicURL   string `json:"publicUrl"`
	SignupMode  string `json:"signupMode"`
	UpdateCheck bool   `json:"updateCheck"`
}

func (s *Server) loadInstance(r *http.Request) (instanceSettings, error) {
	rows, err := s.Q.ListSettings(r.Context())
	if err != nil {
		return instanceSettings{}, err
	}
	raw := map[string]string{}
	for _, row := range rows {
		raw[row.Key] = row.Value
	}
	var out instanceSettings
	var inst struct{ Name, PublicUrl string }
	var signup struct{ Mode string }
	var upd struct{ Check bool }
	json.Unmarshal([]byte(raw["instance"]), &inst)
	json.Unmarshal([]byte(raw["signup"]), &signup)
	json.Unmarshal([]byte(raw["updates"]), &upd)
	out.Name, out.PublicURL, out.SignupMode, out.UpdateCheck = inst.Name, inst.PublicUrl, signup.Mode, upd.Check
	return out, nil
}

func (s *Server) handleGetInstance(w http.ResponseWriter, r *http.Request, _ db.User) {
	cfg, err := s.loadInstance(r)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePutInstance(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req instanceSettings
	if !decode(w, r, &req) {
		return
	}
	if n := len([]rune(req.Name)); n < 1 || n > 64 {
		fieldError(w, "name", "1-64 characters")
		return
	}
	u, err := validPublicURL(req.PublicURL)
	if err != nil {
		fieldError(w, "publicUrl", err.Error())
		return
	}
	req.PublicURL = u
	if req.SignupMode != "invite" && req.SignupMode != "closed" {
		fieldError(w, "signupMode", "choose invite-only or closed")
		return
	}
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()
	q := s.Q.WithTx(tx)
	for k, v := range map[string]any{
		"instance": map[string]string{"name": req.Name, "publicUrl": req.PublicURL},
		"signup":   map[string]string{"mode": req.SignupMode},
		"updates":  map[string]bool{"check": req.UpdateCheck},
	} {
		b, _ := json.Marshal(v)
		if err := q.SetSetting(r.Context(), db.SetSettingParams{Key: k, Value: string(b)}); err != nil {
			apiError(w, http.StatusInternalServerError, "database error")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, req)
}
