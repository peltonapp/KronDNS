package server

import (
	"context"
	"encoding/json"
	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/store/db"
	"net/http"
	"sort"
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

// providerDetail is what the edit dialog needs: the name and the fields that are not secret, with
// their values, and which secret fields are set. A secret is never sent back to the browser.
type providerDetail struct {
	providerJSON
	Values  map[string]string `json:"values"`
	Secrets map[string]bool   `json:"secrets"`
}

// ownProvider loads a credential and its decrypted fields for its owner.
func (s *Server) ownProvider(w http.ResponseWriter, r *http.Request, u db.User) (db.Provider, map[string]string, bool) {
	id, ok := idParam(r)
	if !ok {
		writeError(w, r, http.StatusNotFound)
		return db.Provider{}, nil, false
	}
	p, err := s.Q.GetProvider(r.Context(), id)
	if err != nil || p.UserID != u.ID {
		apiError(w, http.StatusNotFound, "not found")
		return db.Provider{}, nil, false
	}
	plain, err := s.Box.Open(p.CredentialsEnc, "provider:"+p.Kind)
	if err != nil {
		apiError(w, http.StatusConflict, "cannot decrypt the stored credential (was KRONDNS_SECRET_KEY changed?)")
		return db.Provider{}, nil, false
	}
	have := map[string]string{}
	json.Unmarshal(plain, &have)
	return p, have, true
}

func (s *Server) handleGetProvider(w http.ResponseWriter, r *http.Request, u db.User) {
	p, have, ok := s.ownProvider(w, r, u)
	if !ok {
		return
	}
	d := providerDetail{providerJSON: providerJSON{p.ID, p.Kind, p.Name, p.CreatedAt}, Values: map[string]string{}, Secrets: map[string]bool{}}
	if kind, ok := provider.KindInfo(p.Kind); ok {
		for _, f := range kind.Fields {
			if f.Secret {
				d.Secrets[f.Key] = strings.TrimSpace(have[f.Key]) != ""
			} else {
				d.Values[f.Key] = have[f.Key]
			}
		}
	}
	writeJSON(w, http.StatusOK, d)
}

// handleUpdateProvider renames a credential and changes its fields. A secret field left empty keeps
// the stored value, so an edit never needs the secret typed again. The provider cannot be changed.
func (s *Server) handleUpdateProvider(w http.ResponseWriter, r *http.Request, u db.User) {
	p, have, ok := s.ownProvider(w, r, u)
	if !ok {
		return
	}
	var req struct {
		Name        string            `json:"name"`
		Credentials map[string]string `json:"credentials"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if n := len([]rune(req.Name)); n < 1 || n > 64 {
		fieldError(w, "name", "1-64 characters")
		return
	}
	kind, ok := provider.KindInfo(p.Kind)
	if !ok {
		apiError(w, http.StatusConflict, "this provider is no longer supported")
		return
	}
	merged := map[string]string{}
	var changed []string
	for _, f := range kind.Fields {
		v := req.Credentials[f.Key]
		switch {
		case f.Secret && strings.TrimSpace(v) == "":
			v = have[f.Key] // keep the stored secret
		case v != have[f.Key]:
			changed = append(changed, f.Key)
		}
		if !f.Optional && strings.TrimSpace(v) == "" {
			fieldError(w, "credentials", f.Label+" is required")
			return
		}
		merged[f.Key] = v
	}
	creds, _ := json.Marshal(merged)
	up, err := s.NewProvider(p.Kind, creds)
	if err != nil {
		fieldError(w, "credentials", err.Error())
		return
	}
	// Check the changed credentials where the provider allows it, as when they were created.
	if len(changed) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := up.Verify(ctx); err != nil {
			fieldError(w, "credentials", err.Error())
			return
		}
	}
	sealed, err := s.Box.Seal(creds, "provider:"+p.Kind)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not encrypt credentials")
		return
	}
	n, err := s.Q.UpdateProvider(r.Context(), db.UpdateProviderParams{Name: req.Name, CredentialsEnc: sealed, KeyID: "1", ID: p.ID, UserID: u.ID})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fieldError(w, "name", "you already have a provider with that name")
			return
		}
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	if n == 0 {
		apiError(w, http.StatusNotFound, "not found")
		return
	}
	sort.Strings(changed)
	s.audit(r, u, "credential.update", "credential", req.Name, 0, map[string]any{"provider": p.Kind, "fields": changed, "renamed": req.Name != p.Name})
	writeJSON(w, http.StatusOK, providerJSON{p.ID, p.Kind, req.Name, p.CreatedAt})
}
