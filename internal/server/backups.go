package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/store/db"
)

const maxUpload = 1 << 30 // an uploaded backup may be at most 1 GiB

type backupSettings struct {
	Enabled bool `json:"enabled"`
	Keep    int  `json:"keep"` // automatic backups to keep
}

// DefaultBackupKeep is how many automatic backups are kept unless changed.
const DefaultBackupKeep = 14

func loadBackupSettings(ctx context.Context, q *db.Queries) backupSettings {
	cfg := backupSettings{Keep: DefaultBackupKeep}
	if raw, err := q.GetSetting(ctx, "backups"); err == nil {
		json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.Keep < 1 {
		cfg.Keep = DefaultBackupKeep
	}
	return cfg
}

// BackupSchedule is what the daily job asks before each run.
func BackupSchedule(q *db.Queries) func(context.Context) (bool, int) {
	return func(ctx context.Context) (bool, int) {
		c := loadBackupSettings(ctx, q)
		return c.Enabled, c.Keep
	}
}

func (s *Server) backupsOrFail(w http.ResponseWriter) *backup.Manager {
	if s.Backups == nil {
		apiError(w, http.StatusNotImplemented, "backups are not available")
		return nil
	}
	return s.Backups
}

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request, _ db.User) {
	m := s.backupsOrFail(w)
	if m == nil {
		return
	}
	items, err := m.List()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "could not read the backup folder")
		return
	}
	cfg := loadBackupSettings(r.Context(), s.Q)
	req := parseList(r, "newest", backupSorts, "kind")
	found := s.filterBackups(items, req)
	if req.IDs {
		names := make([]string, len(found))
		for i, b := range found {
			names[i] = b.Name
		}
		writeJSON(w, http.StatusOK, idsJSON[string]{IDs: names, Total: len(names)})
		return
	}
	pg := pageSlice(found, req)
	resp := map[string]any{"enabled": cfg.Enabled, "keep": cfg.Keep, "dir": m.Dir,
		"items": pg.Items, "total": pg.Total, "page": pg.Page, "size": pg.Size, "all": len(items)}
	if cfg.Enabled {
		resp["nextRun"] = backup.NextRun(time.Now())
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request, u db.User) {
	m := s.backupsOrFail(w)
	if m == nil {
		return
	}
	info, err := m.Create(r.Context(), backup.KindManual)
	if err != nil {
		slog.Error("manual backup failed", "err", err, "user", u.ID)
		apiError(w, http.StatusInternalServerError, "the backup could not be made")
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request, _ db.User) {
	m := s.backupsOrFail(w)
	if m == nil {
		return
	}
	name := r.PathValue("name")
	path, err := m.Path(name)
	if err != nil {
		apiError(w, http.StatusNotFound, "backup not found")
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request, u db.User) {
	m := s.backupsOrFail(w)
	if m == nil {
		return
	}
	if err := m.Delete(r.PathValue("name")); err != nil {
		if errors.Is(err, backup.ErrNotFound) {
			apiError(w, http.StatusNotFound, "backup not found")
			return
		}
		apiError(w, http.StatusInternalServerError, "could not delete the backup")
		return
	}
	slog.Info("backup deleted", "name", r.PathValue("name"), "user", u.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request, u db.User) {
	m := s.backupsOrFail(w)
	if m == nil {
		return
	}
	name := r.PathValue("name")
	info, err := m.Restore(r.Context(), name)
	if err != nil {
		if errors.Is(err, backup.ErrNotFound) {
			apiError(w, http.StatusNotFound, "backup not found")
			return
		}
		slog.Error("restore failed", "name", name, "err", err, "user", u.ID)
		apiError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	slog.Warn("backup restored", "name", name, "user", u.ID)
	resp := map[string]any{"restored": info}
	if info.KeyMatch != nil && !*info.KeyMatch {
		resp["warning"] = "This backup was made with a different KRONDNS_SECRET_KEY, so the saved provider credentials cannot be decrypted. Create them again."
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleUploadBackup accepts a backup file (multipart, field "file") so a backup taken
// elsewhere can be listed and restored here.
func (s *Server) handleUploadBackup(w http.ResponseWriter, r *http.Request, u db.User) {
	m := s.backupsOrFail(w)
	if m == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	mr, err := r.MultipartReader()
	if err != nil {
		apiError(w, http.StatusBadRequest, "expected a file upload")
		return
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			apiError(w, http.StatusBadRequest, "no file in the upload")
			return
		}
		if err != nil {
			apiError(w, http.StatusRequestEntityTooLarge, "the upload is too large or was cut off")
			return
		}
		if part.FormName() != "file" {
			continue
		}
		info, err := m.Save(r.Context(), part)
		if err != nil {
			apiError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		slog.Info("backup uploaded", "name", info.Name, "user", u.ID)
		writeJSON(w, http.StatusCreated, info)
		return
	}
}

func (s *Server) handlePutBackupSettings(w http.ResponseWriter, r *http.Request, _ db.User) {
	var req backupSettings
	if !decode(w, r, &req) {
		return
	}
	if req.Keep < 1 || req.Keep > 365 {
		fieldError(w, "keep", "keep between 1 and 365 backups")
		return
	}
	b, _ := json.Marshal(req)
	if err := s.Q.SetSetting(r.Context(), db.SetSettingParams{Key: "backups", Value: string(b)}); err != nil {
		apiError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, req)
}
