package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/peltonapp/krondns/internal/mail"
	"github.com/peltonapp/krondns/internal/store/db"
)

type smtpStored struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	From        string `json:"from"`
	Security    string `json:"security"`
	PasswordEnc string `json:"passwordEnc"`
}

func (s *Server) loadSMTP(ctx context.Context) (smtpStored, bool) {
	raw, err := s.Q.GetSetting(ctx, "smtp")
	if err != nil {
		return smtpStored{}, false
	}
	var v smtpStored
	if json.Unmarshal([]byte(raw), &v) != nil || v.Host == "" {
		return smtpStored{}, false
	}
	return v, true
}

// The password is never returned; the UI only learns that one is stored.
func (s *Server) handleGetEmail(w http.ResponseWriter, r *http.Request, _ db.User) {
	v, ok := s.loadSMTP(r.Context())
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true, "host": v.Host, "port": v.Port, "security": v.Security,
		"username": v.Username, "from": v.From, "hasPassword": v.PasswordEnc != "",
	})
}

func (s *Server) handlePutEmail(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Security string `json:"security"`
		Username string `json:"username"`
		Password string `json:"password"` // empty keeps the stored one
		From     string `json:"from"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Host, req.Username, req.From = strings.TrimSpace(req.Host), strings.TrimSpace(req.Username), strings.TrimSpace(req.From)
	switch {
	case req.Host == "" || strings.ContainsAny(req.Host, " /\\\\"):
		fieldError(w, "host", "enter the mail server's host name")
		return
	case req.Port < 1 || req.Port > 65535:
		fieldError(w, "port", "enter a port between 1 and 65535")
		return
	case req.Security != "starttls" && req.Security != "tls" && req.Security != "none":
		fieldError(w, "security", "choose STARTTLS, TLS or none")
		return
	}
	if err := validEmail(req.From); err != nil {
		fieldError(w, "from", "enter a valid sender address")
		return
	}
	old, _ := s.loadSMTP(r.Context())
	enc := ""
	switch {
	case req.Username == "":
		// no login, so no password
	case req.Password != "":
		blob, err := s.Box.Seal([]byte(req.Password), "smtp")
		if err != nil {
			apiError(w, http.StatusInternalServerError, "could not encrypt the password")
			return
		}
		enc = base64.StdEncoding.EncodeToString(blob)
	default:
		enc = old.PasswordEnc
	}
	b, _ := json.Marshal(smtpStored{req.Host, req.Port, req.Username, req.From, req.Security, enc})
	if err := s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: "smtp", Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteEmail(w http.ResponseWriter, r *http.Request, _ db.User) {
	s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: "smtp", Value: "{}"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestEmail(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct{ To string }
	if !decode(w, r, &req) {
		return
	}
	req.To = strings.TrimSpace(req.To)
	if err := validEmail(req.To); err != nil {
		fieldError(w, "to", "enter a valid address")
		return
	}
	cfg, ok := s.smtpConfig(r.Context())
	if !ok {
		apiError(w, http.StatusConflict, "email is not set up yet")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	name := s.instanceInfo(r.Context(), r).Name
	body := "This is a test message from " + strings.NewReplacer("\r", " ", "\n", " ").Replace(name) + ".\n\nIf you can read this, email works.\n"
	if err := mail.Send(ctx, cfg, req.To, "KronDNS test email", body); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "status": 502})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request, _ db.User) {
	writeJSON(w, http.StatusOK, map[string]any{"version": s.Version, "instanceName": s.instanceInfo(r.Context(), r).Name})
}
