package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/store/db"
	"github.com/peltonapp/krondns/internal/updates"
	"github.com/peltonapp/krondns/internal/version"
)

// UpdaterConfig reaches the updater sidecar. Both fields must be set for in-app updates.
type UpdaterConfig struct {
	URL    string
	Secret string
}

func (u UpdaterConfig) enabled() bool { return u.URL != "" && u.Secret != "" }

type updateStatus struct {
	Current         string           `json:"current"`
	Dev             bool             `json:"dev"`
	Latest          *updates.Release `json:"latest"`
	UpdateAvailable bool             `json:"updateAvailable"`
	CheckedAt       *time.Time       `json:"checkedAt"`
	Error           string           `json:"error,omitempty"`
	CanUpdate       bool             `json:"canUpdate"`
	AutoCheck       bool             `json:"autoCheck"`
}

func (s *Server) updateStatus(r *http.Request) updateStatus {
	st := s.Updates.State()
	out := updateStatus{
		Current:   s.Version,
		Dev:       version.IsDev(s.Version),
		Latest:    st.Latest,
		Error:     st.Err,
		CanUpdate: s.Updater.enabled(),
		AutoCheck: s.autoUpdateCheck(r.Context()),
	}
	if !st.CheckedAt.IsZero() {
		out.CheckedAt = &st.CheckedAt
	}
	out.UpdateAvailable = st.Latest != nil && version.Newer(s.Version, st.Latest.Tag)
	return out
}

// autoUpdateCheck reads the instance setting that turns the daily check on.
func (s *Server) autoUpdateCheck(ctx context.Context) bool {
	raw, err := s.Q.GetSetting(ctx, "updates")
	if err != nil {
		return false
	}
	var v struct{ Check bool }
	json.Unmarshal([]byte(raw), &v)
	return v.Check
}

// AutoUpdateCheck is what the background checker asks before it contacts GitHub.
func AutoUpdateCheck(q *db.Queries) func(context.Context) bool {
	s := &Server{Deps: Deps{Q: q}}
	return s.autoUpdateCheck
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request, _ db.User) {
	writeJSON(w, http.StatusOK, s.updateStatus(r))
}

// handleUpdateCheck asks GitHub now. A failed check is not an HTTP error: the page shows
// the reason next to whatever was known before.
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request, u db.User) {
	if s.checkRL.Blocked("check") {
		apiError(w, http.StatusTooManyRequests, "checked a moment ago, try again in a few seconds")
		return
	}
	s.checkRL.Fail("check")
	if _, err := s.Updates.Check(r.Context()); err != nil {
		slog.Warn("update check failed", "err", err, "user", u.ID)
	}
	writeJSON(w, http.StatusOK, s.updateStatus(r))
}

func (s *Server) handlePutUpdateSettings(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req struct {
		Check bool `json:"check"`
	}
	if !decode(w, r, &req) {
		return
	}
	b, _ := json.Marshal(map[string]bool{"check": req.Check})
	if err := s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: "updates", Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"check": req.Check})
}

// handleUpdateApply asks the updater sidecar to pull and start the new version and
// relays its progress (one JSON object per line) to the browser. Only the release that
// the last check found can be installed, so this cannot be used to pick any tag.
func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request, u db.User) {
	if !s.Updater.enabled() {
		apiError(w, http.StatusConflict, "automatic updates are not set up: the updater service is not configured")
		return
	}
	var req struct {
		Tag string `json:"tag"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := s.Updates.State()
	if st.Latest == nil || req.Tag != st.Latest.Tag || !version.Newer(s.Version, st.Latest.Tag) {
		apiError(w, http.StatusConflict, "that version is not an available update, check for updates first")
		return
	}
	if !s.updateMu.TryLock() {
		apiError(w, http.StatusConflict, "an update is already running")
		return
	}
	defer s.updateMu.Unlock()

	// From here on the answer is a stream of JSON lines, so problems are reported as
	// {"stage":"error"} events rather than HTTP statuses.
	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // reverse proxies must not hold the progress back
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	send := func(stage, msg string) {
		b, _ := json.Marshal(map[string]string{"stage": stage, "message": msg})
		w.Write(append(b, '\n'))
		if fl != nil {
			fl.Flush()
		}
	}

	// A restore point first: if the new version misbehaves, the data from before is here.
	if s.Backups != nil {
		send("backup", "")
		if _, err := s.Backups.Create(r.Context(), backup.KindPreUpdate); err != nil {
			slog.Error("backup before update failed", "err", err)
			send("error", "Could not back up the data first, so nothing was changed: "+err.Error())
			return
		}
		send("backup-done", "")
	}

	body, _ := json.Marshal(map[string]string{"tag": req.Tag})
	ureq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.Updater.URL+"/update", strings.NewReader(string(body)))
	if err != nil {
		send("error", "Could not build the update request.")
		return
	}
	ureq.Header.Set("Authorization", "Bearer "+s.Updater.Secret)
	ureq.Header.Set("Content-Type", "application/json")
	slog.Info("update started", "from", s.Version, "to", req.Tag, "user", u.ID)
	resp, err := s.updaterClient.Do(ureq)
	if err != nil {
		slog.Error("updater unreachable", "err", err)
		send("error", "The updater service could not be reached.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		slog.Error("updater refused", "status", resp.Status, "body", strings.TrimSpace(string(msg)))
		send("error", "The updater service refused the update ("+resp.Status+").")
		return
	}

	br := bufio.NewReaderSize(resp.Body, 64<<10)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			w.Write(line)
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			// EOF is the normal end; so is the connection dropping when this very
			// container is replaced. The page polls for the new version either way.
			if !errors.Is(err, io.EOF) {
				slog.Info("update stream ended", "err", err)
			}
			return
		}
	}
}
