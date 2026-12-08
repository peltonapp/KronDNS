package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/peltonapp/krondns/internal/notify"
	"github.com/peltonapp/krondns/internal/store/db"
)

const maxChannels = 5 // per user

type channelJSON struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

// notifier gives handlers the same code that sends real alerts, so a test message and an
// alert can never take different paths.
func (s *Server) notifier() *notify.Notifier { return &notify.Notifier{Q: s.Q, Box: s.Box} }

// summary says where a channel sends, without the secrets.
func (s *Server) channelSummary(row db.NotificationChannel) string {
	plain, err := s.Box.Open(row.ConfigEnc, "notify:"+row.Kind)
	if err != nil {
		return "settings cannot be read"
	}
	var cfg map[string]string
	json.Unmarshal(plain, &cfg)
	if row.Kind == "ntfy" {
		host := "ntfy.sh"
		if u, err := url.Parse(cfg["server"]); err == nil && u.Host != "" {
			host = u.Host
		}
		return host + "/" + cfg["topic"]
	}
	return ""
}

func (s *Server) handleChannelKinds(w http.ResponseWriter, _ *http.Request, _ db.User) {
	writeJSON(w, http.StatusOK, notify.Kinds)
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request, u db.User) {
	rows, err := s.Q.ListChannels(r.Context(), u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	out := make([]channelJSON, 0, len(rows))
	for _, row := range rows {
		k, _ := notify.KindByID(row.Kind)
		out = append(out, channelJSON{row.ID, row.Kind, k.Label, row.Name, s.channelSummary(row)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		Kind   string            `json:"kind"`
		Name   string            `json:"name"`
		Config map[string]string `json:"config"`
	}
	if !decode(w, r, &req) {
		return
	}
	kind, ok := notify.KindByID(req.Kind)
	if !ok {
		fieldError(w, "kind", "choose one of the listed services")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if n := utf8.RuneCountInString(req.Name); n < 1 || n > 64 {
		fieldError(w, "name", "1-64 characters")
		return
	}
	if req.Config == nil {
		req.Config = map[string]string{}
	}
	if _, err := kind.Build(req.Config, u.Role == "admin"); err != nil {
		fieldError(w, "config", err.Error())
		return
	}
	if n, _ := s.Q.CountChannels(r.Context(), u.ID); n >= maxChannels {
		apiError(w, http.StatusConflict, "you can have at most 5 channels; remove one first")
		return
	}
	raw, _ := json.Marshal(req.Config)
	sealed, err := s.Box.Seal(raw, "notify:"+kind.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not encrypt the settings")
		return
	}
	row, err := s.Q.CreateChannel(r.Context(), db.CreateChannelParams{UserID: u.ID, Kind: kind.ID, Name: req.Name, ConfigEnc: sealed})
	if err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusCreated, channelJSON{row.ID, row.Kind, kind.Label, row.Name, s.channelSummary(row)})
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	if n, _ := s.Q.DeleteChannel(r.Context(), db.DeleteChannelParams{ID: id, UserID: u.ID}); n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTestChannel sends a sample alert through one channel, so the person sees that it arrives.
func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	row, err := s.Q.GetChannel(r.Context(), db.GetChannelParams{ID: id, UserID: u.ID})
	if err != nil {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	sender, err := s.notifier().SenderFor(row, u)
	if err != nil {
		apiError(w, http.StatusConflict, err.Error())
		return
	}
	if !s.limitedAction(w, u, "alerttest") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	instance := s.instanceInfo(r.Context(), r).Name
	if err := sender.Send(ctx, notify.Message{
		Subject: "[" + instance + "] Test alert",
		Body:    "This is a test alert from " + instance + ".\n\nIf you can read this, alerts reach you.\n",
	}); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "status": 502})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
