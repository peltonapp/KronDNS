// Package server wires the HTTP surface: API, SSE, and the embedded SPA.
package server

import (
	"database/sql"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/TRC-Loop/krondns/internal/auth"
	"github.com/TRC-Loop/krondns/internal/secrets"
	"github.com/TRC-Loop/krondns/internal/store/db"
)

type Deps struct {
	DB   *sql.DB
	Q    *db.Queries
	Box  *secrets.Box
	Gate *auth.SetupGate
}

type Server struct {
	Deps
	loginPair  *auth.Limiter
	loginIP    *auth.Limiter
	setupIP    *auth.Limiter
	avatarHTTP *http.Client
}

func New(spa fs.FS, d Deps) http.Handler {
	s := &Server{
		Deps:       d,
		loginPair:  auth.NewLimiter(5, 15*time.Minute),
		loginIP:    auth.NewLimiter(30, 15*time.Minute),
		setupIP:    auth.NewLimiter(10, 5*time.Minute),
		avatarHTTP: &http.Client{Timeout: 5 * time.Second},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	})

	mux.HandleFunc("GET /api/setup/status", s.handleSetupStatus)
	mux.HandleFunc("POST /api/setup/verify", s.handleSetupVerify)
	mux.HandleFunc("POST /api/setup/complete", s.handleSetupComplete)

	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.requireUser(s.handleMe))
	mux.HandleFunc("PATCH /api/profile", s.requireUser(s.handleUpdateProfile))
	mux.HandleFunc("POST /api/profile/password", s.requireUser(s.handleChangePassword))
	mux.HandleFunc("GET /api/settings/instance", s.requireAdmin(s.handleGetInstance))
	mux.HandleFunc("PUT /api/settings/instance", s.requireAdmin(s.handlePutInstance))
	mux.HandleFunc("GET /api/avatar/{id}", s.requireUser(s.handleAvatar))

	// Unknown API paths must not fall through to the SPA.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound)
	})
	mux.Handle("/", spaHandler(spa))
	return recoverer(securityHeaders(sameOrigin(mux)))
}

// spaHandler serves static files and falls back to index.html for client routes.
func spaHandler(spa fs.FS) http.Handler {
	files := http.FileServerFS(spa)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(spa, p); err != nil {
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}
