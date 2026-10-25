package server

import (
	"context"
	"encoding/json"
	"github.com/TRC-Loop/krondns/internal/provider"
	"github.com/TRC-Loop/krondns/internal/store/db"
	"net/http"
	"strings"
	"time"
)

// ---- providers ------------------------------------------------------------

func (s *Server) handleProviderKinds(w http.ResponseWriter, _ *http.Request, _ db.User) {
	writeJSON(w, http.StatusOK, provider.Kinds())
}

type providerJSON struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, r *http.Request, u db.User) {
	var req struct {
		Kind        string            `json:"kind"`
		Name        string            `json:"name"`
		Credentials map[string]string `json:"credentials"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	kind, ok := provider.KindInfo(req.Kind)
	if !ok {
		fieldError(w, "kind", "unknown provider")
		return
	}
	if n := len([]rune(req.Name)); n < 1 || n > 64 {
		fieldError(w, "name", "1-64 characters")
		return
	}
	for _, f := range kind.Fields {
		if !f.Optional && strings.TrimSpace(req.Credentials[f.Key]) == "" {
			fieldError(w, "credentials", f.Label+" is required")
			return
		}
	}
	creds, _ := json.Marshal(req.Credentials)
	// Prove the credentials work before storing them.
	up, err := s.NewProvider(req.Kind, creds)
	if err != nil {
		fieldError(w, "credentials", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := up.Verify(ctx); err != nil {
		fieldError(w, "credentials", err.Error())
		return
	}
	sealed, err := s.Box.Seal(creds, "provider:"+req.Kind)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not encrypt credentials")
		return
	}
	p, err := s.Q.CreateProvider(r.Context(), db.CreateProviderParams{
		UserID: u.ID, Kind: req.Kind, Name: req.Name, CredentialsEnc: sealed, KeyID: "1",
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fieldError(w, "name", "you already have a provider with that name")
			return
		}
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	s.audit(r, u, "credential.create", "credential", p.Name, 0, map[string]any{"provider": p.Kind})
	writeJSON(w, http.StatusCreated, providerJSON{p.ID, p.Kind, p.Name, p.CreatedAt})
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request, u db.User) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return
	}
	p, err := s.Q.GetProvider(r.Context(), id)
	if err != nil || p.UserID != u.ID {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	if n, _ := s.Q.CountRecordsForProvider(r.Context(), id); n > 0 {
		apiError(w, http.StatusConflict, "this provider still has records; delete them first")
		return
	}
	s.Q.DeleteProvider(r.Context(), db.DeleteProviderParams{ID: id, UserID: u.ID})
	s.audit(r, u, "credential.delete", "credential", p.Name, 0, map[string]any{"provider": p.Kind})
	w.WriteHeader(http.StatusNoContent)
}
