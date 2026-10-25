package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/mail"
	"github.com/TRC-Loop/krondns/internal/secrets"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

const inviteTTL = 7 * 24 * time.Hour

type adminUserJSON struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
	Role        string `json:"role"`
	CreatedAt   string `json:"createdAt"`
	Self        bool   `json:"self"`
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, me db.User) {
	rows, err := s.Q.ListUsers(r.Context())
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]adminUserJSON, 0, len(rows))
	for _, u := range rows {
		out = append(out, adminUserJSON{u.ID, u.Username, u.DisplayName, u.Email.String, u.Role, u.CreatedAt, u.ID == me.ID})
	}
	writeJSON(w, http.StatusOK, out)
}

// checkNewAccount validates the fields shared by "admin creates user" and "invite accepted".
func checkNewAccount(username, displayName, email, password string) (string, error) {
	username = strings.TrimSpace(username)
	if err := validUsername(username); err != nil {
		return "", err
	}
	if email != "" {
		if err := validEmail(email); err != nil {
			return "", err
		}
	}
	if err := validDisplayName(displayName); err != nil {
		return "", err
	}
	if err := validPassword(password); err != nil {
		return "", err
	}
	return username, nil
}

func uniqueViolation(err error) bool { return err != nil && strings.Contains(err.Error(), "UNIQUE") }

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Password    string `json:"password"`
		Role        string `json:"role"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if req.DisplayName == "" {
		req.DisplayName = strings.TrimSpace(req.Username)
	}
	if req.Role != "user" && req.Role != "admin" {
		fieldError(w, "role", "choose user or admin")
		return
	}
	username, err := checkNewAccount(req.Username, req.DisplayName, req.Email, req.Password)
	if err != nil {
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
	u, err := s.Q.CreateUser(r.Context(), db.CreateUserParams{
		Username: username, Email: sql.NullString{String: req.Email, Valid: req.Email != ""},
		DisplayName: req.DisplayName, PasswordHash: hash, Role: req.Role, AvatarSource: "initials",
	})
	if uniqueViolation(err) {
		fieldError(w, "username", "that username or email is already taken")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusCreated, adminUserJSON{u.ID, u.Username, u.DisplayName, u.Email.String, u.Role, u.CreatedAt, false})
}

// guardLastAdmin stops the instance from losing its only administrator.
func (s *Server) guardLastAdmin(w http.ResponseWriter, r *http.Request, target db.User) bool {
	if target.Role != "admin" {
		return true
	}
	if n, err := s.Q.CountAdmins(r.Context()); err == nil && n <= 1 {
		apiError(w, http.StatusConflict, "this is the only administrator")
		return false
	}
	return true
}

func (s *Server) handleUpdateUserRole(w http.ResponseWriter, r *http.Request, me db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	var req struct{ Role string }
	if !decode(w, r, &req) {
		return
	}
	if req.Role != "user" && req.Role != "admin" {
		fieldError(w, "role", "choose user or admin")
		return
	}
	target, err := s.Q.GetUser(r.Context(), id)
	if err != nil {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	if req.Role == "user" && !s.guardLastAdmin(w, r, target) {
		return
	}
	if err := s.Q.UpdateUserRole(r.Context(), db.UpdateUserRoleParams{Role: req.Role, ID: id}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request, me db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if id == me.ID {
		apiError(w, http.StatusConflict, "you cannot delete your own account here")
		return
	}
	target, err := s.Q.GetUser(r.Context(), id)
	if err != nil {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	if !s.guardLastAdmin(w, r, target) {
		return
	}
	// Their hosts, records, tokens, sessions and invites go with them (foreign keys cascade).
	if _, err := s.Q.DeleteUser(r.Context(), id); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- invites --------------------------------------------------------------

type instanceInfo struct{ Name, PublicURL string }

func (s *Server) instanceInfo(ctx context.Context, r *http.Request) instanceInfo {
	info := instanceInfo{Name: "KronDNS"}
	if raw, err := s.Q.GetSetting(ctx, "instance"); err == nil {
		var v struct{ Name, PublicUrl string }
		json.Unmarshal([]byte(raw), &v)
		if v.Name != "" {
			info.Name = v.Name
		}
		info.PublicURL = v.PublicUrl
	}
	if info.PublicURL == "" {
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		info.PublicURL = scheme + "://" + r.Host
	}
	return info
}

func (s *Server) smtpConfig(ctx context.Context) (mail.Config, bool) {
	raw, err := s.Q.GetSetting(ctx, "smtp")
	if err != nil {
		return mail.Config{}, false
	}
	var v struct {
		Host, Username, From, Security, PasswordEnc string
		Port                                        int
	}
	if json.Unmarshal([]byte(raw), &v) != nil || v.Host == "" {
		return mail.Config{}, false
	}
	pw := ""
	if v.PasswordEnc != "" {
		blob, err := base64.StdEncoding.DecodeString(v.PasswordEnc)
		if err != nil {
			return mail.Config{}, false
		}
		plain, err := s.Box.Open(blob, "smtp")
		if err != nil {
			return mail.Config{}, false
		}
		pw = string(plain)
	}
	return mail.Config{Host: v.Host, Port: v.Port, Username: v.Username, Password: pw, From: v.From, Security: v.Security}, true
}

type inviteJSON struct {
	ID        int64  `json:"id"`
	Email     string `json:"email,omitempty"`
	Role      string `json:"role"`
	ExpiresAt string `json:"expiresAt"`
	CreatedAt string `json:"createdAt"`
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request, _ db.User) {
	rows, err := s.Q.ListPendingInvites(r.Context(), now())
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]inviteJSON, 0, len(rows))
	for _, i := range rows {
		out = append(out, inviteJSON{i.ID, i.Email.String, i.Role, i.ExpiresAt, i.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request, me db.User) {
	var req struct {
		Email     string `json:"email"`
		Role      string `json:"role"`
		SendEmail bool   `json:"sendEmail"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if req.Role != "user" && req.Role != "admin" {
		fieldError(w, "role", "choose user or admin")
		return
	}
	if req.Email != "" {
		if err := validEmail(req.Email); err != nil {
			fieldError(w, "email", err.Error())
			return
		}
	}
	if req.SendEmail && req.Email == "" {
		fieldError(w, "email", "enter an email address to send the invite to")
		return
	}
	value, hash := auth.NewToken()
	exp := time.Now().Add(inviteTTL)
	inv, err := s.Q.CreateInvite(r.Context(), db.CreateInviteParams{
		TokenHash: hash, Email: sql.NullString{String: req.Email, Valid: req.Email != ""},
		Role: req.Role, CreatedBy: me.ID, ExpiresAt: exp.UTC().Format(timeFmt),
	})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	info := s.instanceInfo(r.Context(), r)
	link := info.PublicURL + "/invite/" + value
	resp := map[string]any{"id": inv.ID, "link": link, "expiresAt": inv.ExpiresAt, "emailed": false}

	if req.SendEmail {
		cfg, ok := s.smtpConfig(r.Context())
		switch {
		case !ok:
			resp["emailError"] = "email is not set up on this instance; share the link instead"
		default:
			name := strings.NewReplacer("\r", " ", "\n", " ").Replace(info.Name)
			body := fmt.Sprintf("Hi,\n\n%s invited you to %s.\n\nCreate your account here:\n%s\n\nThe link works once and expires on %s.\n",
				me.DisplayName, name, link, exp.UTC().Format("2 Jan 2006"))
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			if err := mail.Send(ctx, cfg, req.Email, "You're invited to "+name, body); err != nil {
				resp["emailError"] = err.Error()
			} else {
				resp["emailed"] = true
			}
		}
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleDeleteInvite(w http.ResponseWriter, r *http.Request, _ db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if n, _ := s.Q.DeleteInvite(r.Context(), id); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) lookupInvite(r *http.Request, q *db.Queries) (db.Invite, bool) {
	inv, err := q.GetInviteByHash(r.Context(), db.GetInviteByHashParams{TokenHash: auth.HashToken(r.PathValue("token")), ExpiresAt: now()})
	return inv, err == nil
}

func (s *Server) handleInviteCheck(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if s.inviteIP.Blocked(ip) {
		apiError(w, http.StatusTooManyRequests, "too many attempts")
		return
	}
	inv, ok := s.lookupInvite(r, s.Q)
	if !ok {
		s.inviteIP.Fail(ip)
		apiError(w, http.StatusNotFound, "this invite is invalid or has expired")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"email": inv.Email.String, "instanceName": s.instanceInfo(r.Context(), r).Name})
}

func (s *Server) handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if s.inviteIP.Blocked(ip) {
		apiError(w, http.StatusTooManyRequests, "too many attempts")
		return
	}
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Password    string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()
	q := s.Q.WithTx(tx)

	inv, ok := s.lookupInvite(r, q)
	if !ok {
		s.inviteIP.Fail(ip)
		apiError(w, http.StatusNotFound, "this invite is invalid or has expired")
		return
	}
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Email = strings.TrimSpace(req.Email)
	if inv.Email.Valid {
		req.Email = inv.Email.String // the invite fixes the address
	}
	if req.DisplayName == "" {
		req.DisplayName = strings.TrimSpace(req.Username)
	}
	username, err := checkNewAccount(req.Username, req.DisplayName, req.Email, req.Password)
	if err != nil {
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
	user, err := q.CreateUser(r.Context(), db.CreateUserParams{
		Username: username, Email: sql.NullString{String: req.Email, Valid: req.Email != ""},
		DisplayName: req.DisplayName, PasswordHash: hash, Role: inv.Role, AvatarSource: "initials",
	})
	if uniqueViolation(err) {
		fieldError(w, "username", "that username or email is already taken")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	if n, err := q.MarkInviteUsed(r.Context(), db.MarkInviteUsedParams{UsedAt: sql.NullString{String: now(), Valid: true}, ID: inv.ID}); err != nil || n == 0 {
		apiError(w, http.StatusConflict, "this invite was already used")
		return
	}
	if err := s.startSession(w, r, q, user.ID); err != nil {
		apiError(w, http.StatusInternalServerError, "could not start session")
		return
	}
	if err := tx.Commit(); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusCreated, toUserJSON(user))
}
