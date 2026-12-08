package server

import (
	"encoding/json"
	"github.com/peltonapp/krondns/internal/scheduler"
	"net/http"
	"time"

	"github.com/peltonapp/krondns/internal/store/db"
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
	var upd struct{ Check bool }
	json.Unmarshal([]byte(raw["instance"]), &inst)
	json.Unmarshal([]byte(raw["updates"]), &upd)
	out.Name, out.PublicURL, out.UpdateCheck = inst.Name, inst.PublicUrl, upd.Check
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
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()
	q := s.Q.WithTx(tx)
	// The update check is its own setting (Settings → About), so it is left alone here.
	b, _ := json.Marshal(map[string]string{"name": req.Name, "publicUrl": req.PublicURL})
	if err := q.SetSetting(r.Context(), db.SetSettingParams{Key: "instance", Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	if err := tx.Commit(); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) handleGetIPSources(w http.ResponseWriter, r *http.Request, _ db.User) {
	src := defaultIPSources
	if raw, err := s.Q.GetSetting(r.Context(), "ip_sources"); err == nil {
		json.Unmarshal([]byte(raw), &src)
	}
	writeJSON(w, http.StatusOK, map[string]any{"stun": src.STUN, "https": src.HTTPS, "defaults": defaultIPSources})
}

func (s *Server) handlePutIPSources(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req ipSources
	if !decode(w, r, &req) {
		return
	}
	if req.STUN == nil {
		req.STUN = []string{}
	}
	if err := validateIPSources(&req); err != nil {
		if v, ok := asValidation(err); ok {
			fieldError(w, v.field, v.msg)
		}
		return
	}
	b, _ := json.Marshal(req)
	if err := s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: "ip_sources", Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// ---- how often the address is looked up -------------------------------------

type detectSettings struct {
	// Seconds between lookups; 0 means manual (Update now, the webhook and devices only).
	Seconds int `json:"seconds"`
	// Default is what applies until a choice is saved.
	Default int `json:"default"`
}

func (s *Server) handleGetDetectInterval(w http.ResponseWriter, r *http.Request, _ db.User) {
	def := s.DetectDefault
	if def == 0 {
		def = time.Minute
	}
	iv := scheduler.LoadInterval(r.Context(), s.Q, def)
	writeJSON(w, http.StatusOK, detectSettings{Seconds: int(iv / time.Second), Default: int(def / time.Second)})
}

func (s *Server) handlePutDetectInterval(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req struct{ Seconds int }
	if !decode(w, r, &req) {
		return
	}
	if !scheduler.ValidSeconds(req.Seconds) {
		fieldError(w, "seconds", "choose 0 (manual) or between 10 seconds and 1 year")
		return
	}
	b, _ := json.Marshal(map[string]int{"seconds": req.Seconds})
	if err := s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: scheduler.SettingKey, Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.handleGetDetectInterval(w, r, db.User{})
}
