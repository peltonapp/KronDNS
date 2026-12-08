package server

import (
	"context"
	"net/http"
	"time"

	"github.com/peltonapp/krondns/internal/mail"
	"github.com/peltonapp/krondns/internal/notify"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
)

// smtpMailer sends through the instance's SMTP settings.
type smtpMailer struct{ s *Server }

func (m smtpMailer) Send(ctx context.Context, to, subject, body string) error {
	cfg, ok := m.s.smtpConfig(ctx)
	if !ok {
		return notify.ErrNotConfigured
	}
	return mail.Send(ctx, cfg, to, subject, body)
}

// NewMailer returns a Mailer that reads the SMTP settings at the moment of sending, so a
// change in Settings, Email applies to alerts at once.
func NewMailer(q *db.Queries, box *secrets.Box) notify.Mailer {
	return smtpMailer{&Server{Deps: Deps{Q: q, Box: box}}}
}

// InstanceName reads the instance name for alert subjects.
func InstanceName(q *db.Queries) func(context.Context) string {
	s := &Server{Deps: Deps{Q: q}}
	return func(ctx context.Context) string {
		r := &http.Request{Host: "localhost"}
		return s.instanceInfo(ctx, r).Name
	}
}

func (s *Server) handleGetNotifications(w http.ResponseWriter, r *http.Request, u db.User) {
	prefs, err := notify.Load(r.Context(), s.Q, u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	_, smtp := s.smtpConfig(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"prefs": prefs,
		"email": map[string]any{"address": u.Email.String, "hasAddress": u.Email.Valid && u.Email.String != "", "smtpReady": smtp},
	})
}

func (s *Server) handlePutNotifications(w http.ResponseWriter, r *http.Request, u db.User) {
	var p notify.Prefs
	if !decode(w, r, &p) {
		return
	}
	if err := p.Valid(); err != nil {
		fieldError(w, "flapCount", err.Error())
		return
	}
	if err := notify.Save(r.Context(), s.Q, u.ID, p); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleTestNotification sends a sample alert to the signed-in user.
func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request, u db.User) {
	if !u.Email.Valid || u.Email.String == "" {
		fieldError(w, "email", "add an email address to your profile first")
		return
	}
	if _, ok := s.smtpConfig(r.Context()); !ok {
		apiError(w, http.StatusConflict, notify.ErrNotConfigured.Error())
		return
	}
	// Only a message that is really about to go out counts against the limit.
	if !s.limitedAction(w, u, "alerttest") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	ch := notify.EmailChannel{Mail: smtpMailer{s}}
	err := notify.Test(ctx, ch, notify.Recipient{UserID: u.ID, Name: u.DisplayName, Email: u.Email.String}, s.instanceInfo(r.Context(), r).Name)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case err == notify.ErrNotConfigured:
		apiError(w, http.StatusConflict, err.Error())
	default:
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "status": 502})
	}
}
