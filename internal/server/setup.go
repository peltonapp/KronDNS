package server

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
)

const setupCookie = "krondns_setup"

var defaultIPSources = ipSources{
	STUN:  []string{"stun.cloudflare.com:3478", "stun.l.google.com:19302"},
	HTTPS: []string{"https://api.ipify.org", "https://icanhazip.com", "https://checkip.amazonaws.com"},
}

type ipSources struct {
	STUN  []string `json:"stun"`
	HTTPS []string `json:"https"`
}

type smtpSettings struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"` // plaintext on the wire only; stored sealed
	From     string `json:"from"`
	Security string `json:"security"` // starttls | tls | none
}

type setupRequest struct {
	Username     string        `json:"username"`
	Email        string        `json:"email"`
	DisplayName  string        `json:"displayName"`
	Password     string        `json:"password"`
	Gravatar     bool          `json:"gravatar"`
	InstanceName string        `json:"instanceName"`
	PublicURL    string        `json:"publicUrl"`
	SignupMode   string        `json:"signupMode"` // invite | closed
	SMTP         *smtpSettings `json:"smtp"`
	IPSources    *ipSources    `json:"ipSources"`
	UpdateCheck  bool          `json:"updateCheck"`
	Backups      bool          `json:"backups"`
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	need, err := s.needsSetup(r)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	resp := map[string]any{"needsSetup": need}
	if need {
		resp["defaults"] = map[string]any{"ipSources": defaultIPSources}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSetupVerify(w http.ResponseWriter, r *http.Request) {
	if need, err := s.needsSetup(r); err != nil || !need {
		apiError(w, http.StatusConflict, "already set up")
		return
	}
	ip := clientIP(r)
	if s.setupIP.Blocked(ip) {
		w.Header().Set("Retry-After", "300")
		apiError(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var req struct{ Code string }
	if !decode(w, r, &req) {
		return
	}
	token, ok := s.Gate.Verify(req.Code)
	if !ok {
		s.setupIP.Fail(ip)
		apiError(w, http.StatusUnauthorized, "that code is wrong; if it keeps failing, check the log for a new one")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: setupCookie, Value: token, Path: "/", MaxAge: int((30 * time.Minute).Seconds()),
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) validateSetup(req *setupRequest) error {
	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.TrimSpace(req.Email)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.InstanceName = strings.TrimSpace(req.InstanceName)
	if err := validUsername(req.Username); err != nil {
		return err
	}
	if req.Email != "" {
		if err := validEmail(req.Email); err != nil {
			return err
		}
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Username
	}
	if err := validDisplayName(req.DisplayName); err != nil {
		return err
	}
	if err := validPassword(req.Password); err != nil {
		return err
	}
	if req.Gravatar && req.Email == "" {
		return bad("gravatar", "Gravatar needs an email address")
	}
	if n := len([]rune(req.InstanceName)); n < 1 || n > 64 {
		return bad("instanceName", "1-64 characters")
	}
	u, err := validPublicURL(req.PublicURL)
	if err != nil {
		return err
	}
	req.PublicURL = u
	if m := req.SMTP; m != nil {
		if m.Host == "" || m.Port < 1 || m.Port > 65535 {
			return bad("smtp", "SMTP host and a valid port are required")
		}
		if m.Security != "starttls" && m.Security != "tls" && m.Security != "none" {
			return bad("smtp", "invalid SMTP security mode")
		}
		if err := validEmail(m.From); err != nil {
			return bad("smtp", "SMTP 'from' must be a valid email address")
		}
	}
	if req.IPSources == nil {
		req.IPSources = &defaultIPSources
	}
	if err := validateIPSources(req.IPSources); err != nil {
		return err
	}
	return nil
}

func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(setupCookie)
	if err != nil || !s.Gate.Valid(c.Value) {
		apiError(w, http.StatusUnauthorized, "setup code required")
		return
	}
	var req setupRequest
	if !decode(w, r, &req) {
		return
	}
	if err := s.validateSetup(&req); err != nil {
		if v, ok := asValidation(err); ok {
			fieldError(w, v.field, v.msg)
		}
		return
	}
	hash, err := secrets.HashPassword(req.Password)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not hash password")
		return
	}
	settings := map[string]any{
		"instance":   map[string]string{"name": req.InstanceName, "publicUrl": req.PublicURL},
		"ip_sources": req.IPSources,
		"updates":    map[string]bool{"check": req.UpdateCheck},
		"backups":    backupSettings{Enabled: req.Backups, Keep: DefaultBackupKeep},
	}
	if m := req.SMTP; m != nil {
		sealed := ""
		if m.Password != "" {
			blob, err := s.Box.Seal([]byte(m.Password), "smtp")
			if err != nil {
				apiError(w, http.StatusInternalServerError, "could not encrypt SMTP password")
				return
			}
			sealed = base64.StdEncoding.EncodeToString(blob)
		}
		settings["smtp"] = map[string]any{
			"host": m.Host, "port": m.Port, "username": m.Username, "from": m.From,
			"security": m.Security, "passwordEnc": sealed,
		}
	}

	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()
	q := s.Q.WithTx(tx)

	if n, err := q.CountUsers(r.Context()); err != nil || n != 0 {
		apiError(w, http.StatusConflict, "already set up")
		return
	}
	avatar := "initials"
	if req.Gravatar {
		avatar = "gravatar"
	}
	user, err := q.CreateUser(r.Context(), db.CreateUserParams{
		Username: req.Username, Email: sql.NullString{String: req.Email, Valid: req.Email != ""},
		DisplayName: req.DisplayName, PasswordHash: hash, Role: "admin", AvatarSource: avatar,
	})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not create account")
		return
	}
	for k, v := range settings {
		b, _ := json.Marshal(v)
		if err := q.SetSetting(r.Context(), db.SetSettingParams{Key: k, Value: string(b)}); err != nil {
			apiError(w, http.StatusInternalServerError, "could not save settings")
			return
		}
	}
	if err := s.startSession(w, r, q, user.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "could not start session")
		return
	}
	if err := tx.Commit(); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.Gate.Close()
	http.SetCookie(w, &http.Cookie{Name: setupCookie, Value: "", Path: "/", MaxAge: -1})
	s.audit(r, user, "setup.complete", "user", user.Username, 0, nil)
	writeJSON(w, http.StatusCreated, toUserJSON(user))
}

func validateIPSources(src *ipSources) error {
	if len(src.HTTPS) == 0 || len(src.HTTPS) > 10 || len(src.STUN) > 10 {
		return bad("ipSources", "provide 1-10 HTTPS echo endpoints and at most 10 STUN servers")
	}
	for _, h := range src.STUN {
		if err := validHostPort("ipSources", h); err != nil {
			return err
		}
	}
	for _, h := range src.HTTPS {
		if err := validHTTPSURL("ipSources", h); err != nil {
			return err
		}
	}
	return nil
}
