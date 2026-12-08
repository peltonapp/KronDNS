// Package server wires the HTTP surface: API, SSE, and the embedded SPA.
package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/peltonapp/krondns/internal/auth"
	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/engine"
	"github.com/peltonapp/krondns/internal/ipdetect"
	"github.com/peltonapp/krondns/internal/provider"
	"github.com/peltonapp/krondns/internal/secrets"
	"github.com/peltonapp/krondns/internal/store/db"
	"github.com/peltonapp/krondns/internal/updates"
)

type Deps struct {
	DB     *sql.DB
	Q      *db.Queries
	Box    *secrets.Box
	Gate   *auth.SetupGate
	Engine *engine.Engine
	// Detect finds the public address and reports it for hosts; tests replace it.
	// Defaults to the real detector.
	Detect func(ctx context.Context, hosts []db.Host) (ipdetect.Result, error)
	// DetectDefault is how often the address is looked up until Settings say otherwise.
	DetectDefault time.Duration
	// Version is the running build, shown in Settings → About.
	Version string
	// Backups makes and restores database backups; nil disables the backup API.
	Backups *backup.Manager
	// Updates looks up the latest release; defaults to the GitHub API.
	Updates *updates.Checker
	// Updater is the sidecar that performs in-app updates; without it Settings only reports them.
	Updater UpdaterConfig
	// NewProvider builds an adapter to verify credentials; defaults to provider.New.
	NewProvider func(kind string, creds json.RawMessage) (provider.Updater, error)
}

type Server struct {
	Deps
	loginPair  *auth.Limiter
	loginIP    *auth.Limiter
	loginAcct  *auth.Limiter // failures per account name across every address
	acctGate   acctGate
	captcha    *auth.Captcha
	captchaIP  *auth.Limiter
	setupIP    *auth.Limiter
	pushIP     *auth.Limiter
	previewIP  *auth.Limiter
	inviteIP   *auth.Limiter
	triggerRL  *auth.Limiter
	checkRL    *auth.Limiter
	secRL      *auth.Limiter // password re-checks before security changes
	tickets    *ticketStore
	ceremonies *ceremonies
	updateMu   sync.Mutex
	// updaterClient has no timeout: an update takes minutes, and the request context ends it.
	updaterClient *http.Client
	dc            detectCache
	avatarHTTP    *http.Client
}

func init() {
	// Not in every system's MIME table, and browsers ignore a manifest served as text/plain.
	mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

func New(spa fs.FS, d Deps) http.Handler {
	if d.NewProvider == nil {
		d.NewProvider = provider.New
	}
	if d.Updates == nil {
		d.Updates = updates.New("", d.Version)
	}
	s := &Server{
		Deps:          d,
		loginPair:     auth.NewLimiter(5, 15*time.Minute),
		loginIP:       auth.NewLimiter(30, 15*time.Minute),
		loginAcct:     auth.NewLimiter(1<<30, 15*time.Minute), // only counts: the response to it is a pause, not a block
		captcha:       auth.NewCaptcha(),
		captchaIP:     auth.NewLimiter(30, time.Minute),
		setupIP:       auth.NewLimiter(10, 5*time.Minute),
		pushIP:        auth.NewLimiter(20, 5*time.Minute),
		previewIP:     auth.NewLimiter(30, time.Minute),
		inviteIP:      auth.NewLimiter(20, 10*time.Minute),
		triggerRL:     auth.NewLimiter(1, 5*time.Second),
		checkRL:       auth.NewLimiter(1, 10*time.Second),
		secRL:         auth.NewLimiter(5, 15*time.Minute),
		tickets:       newTicketStore(),
		ceremonies:    newCeremonies(),
		updaterClient: &http.Client{},
		avatarHTTP:    &http.Client{Timeout: 5 * time.Second},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	})

	mux.HandleFunc("GET /api/setup/status", s.handleSetupStatus)
	mux.HandleFunc("POST /api/setup/verify", s.handleSetupVerify)
	mux.HandleFunc("POST /api/setup/complete", s.handleSetupComplete)

	mux.HandleFunc("GET /api/auth/options", s.handleAuthOptions)
	mux.HandleFunc("GET /api/auth/captcha", s.handleCaptcha)
	mux.HandleFunc("GET /api/settings/signin", s.requireAdmin(s.handleGetSignin))
	mux.HandleFunc("PUT /api/settings/signin", s.requireAdmin(s.audited("settings.signin", "settings", fixed("Sign-in protection"), s.handlePutSignin)))
	mux.HandleFunc("GET /api/settings/connection", s.requireAdmin(s.handleConnection))
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/login/2fa", s.handleLogin2FA)
	mux.HandleFunc("POST /api/auth/passkey/begin", s.handlePasskeyLoginBegin)
	mux.HandleFunc("POST /api/auth/passkey/finish", s.handlePasskeyLoginFinish)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.requireUser(s.handleMe))
	mux.HandleFunc("GET /api/settings/ip-sources", s.requireAdmin(s.handleGetIPSources))
	mux.HandleFunc("PUT /api/settings/ip-sources", s.requireAdmin(s.audited("settings.ip_sources", "settings", fixed("IP detection"), s.handlePutIPSources)))
	mux.HandleFunc("GET /api/users", s.requireAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/users", s.requireAdmin(s.handleCreateUser))
	mux.HandleFunc("PATCH /api/users/{id}", s.requireAdmin(s.handleUpdateUserRole))
	mux.HandleFunc("DELETE /api/users/{id}", s.requireAdmin(s.handleDeleteUser))
	mux.HandleFunc("GET /api/invites", s.requireAdmin(s.handleListInvites))
	mux.HandleFunc("POST /api/invites", s.requireAdmin(s.handleCreateInvite))
	mux.HandleFunc("DELETE /api/invites/{id}", s.requireAdmin(s.handleDeleteInvite))
	mux.HandleFunc("GET /api/invites/{token}/check", s.handleInviteCheck)
	mux.HandleFunc("POST /api/invites/{token}/accept", s.handleInviteAccept)
	mux.HandleFunc("GET /api/settings/email", s.requireAdmin(s.handleGetEmail))
	mux.HandleFunc("PUT /api/settings/email", s.requireAdmin(s.audited("settings.email", "settings", fixed("Email"), s.handlePutEmail)))
	mux.HandleFunc("DELETE /api/settings/email", s.requireAdmin(s.audited("settings.email_removed", "settings", fixed("Email"), s.handleDeleteEmail)))
	mux.HandleFunc("POST /api/settings/email/test", s.requireAdmin(s.handleTestEmail))
	mux.HandleFunc("GET /api/about", s.requireUser(s.handleAbout))
	mux.HandleFunc("GET /api/notifications", s.requireUser(s.handleGetNotifications))
	mux.HandleFunc("PUT /api/notifications", s.requireUser(s.handlePutNotifications))
	mux.HandleFunc("POST /api/notifications/test", s.requireUser(s.handleTestNotification))
	mux.HandleFunc("GET /api/notifications/kinds", s.requireUser(s.handleChannelKinds))
	mux.HandleFunc("GET /api/notifications/channels", s.requireUser(s.handleListChannels))
	mux.HandleFunc("POST /api/notifications/channels", s.requireUser(s.handleCreateChannel))
	mux.HandleFunc("DELETE /api/notifications/channels/{id}", s.requireUser(s.handleDeleteChannel))
	mux.HandleFunc("POST /api/notifications/channels/{id}/test", s.requireUser(s.handleTestChannel))
	mux.HandleFunc("GET /api/update", s.requireAdmin(s.handleUpdateStatus))
	mux.HandleFunc("POST /api/update/check", s.requireAdmin(s.handleUpdateCheck))
	mux.HandleFunc("POST /api/update/apply", s.requireAdmin(s.audited("update.apply", "update", fixed("KronDNS"), s.handleUpdateApply)))
	mux.HandleFunc("GET /api/backups", s.requireAdmin(s.handleListBackups))
	mux.HandleFunc("POST /api/backups", s.requireAdmin(s.audited("backup.create", "backup", fixed("manual backup"), s.handleCreateBackup)))
	mux.HandleFunc("POST /api/backups/upload", s.requireAdmin(s.audited("backup.upload", "backup", fixed("uploaded backup"), s.handleUploadBackup)))
	mux.HandleFunc("GET /api/backups/{name}/download", s.requireAdmin(s.handleDownloadBackup))
	mux.HandleFunc("DELETE /api/backups/{name}", s.requireAdmin(s.audited("backup.delete", "backup", pathName("name"), s.handleDeleteBackup)))
	mux.HandleFunc("POST /api/backups/{name}/restore", s.requireAdmin(s.audited("backup.restore", "backup", pathName("name"), s.handleRestoreBackup)))
	mux.HandleFunc("PUT /api/settings/backups", s.requireAdmin(s.audited("settings.backups", "settings", fixed("Backups"), s.handlePutBackupSettings)))
	mux.HandleFunc("PUT /api/settings/updates", s.requireAdmin(s.audited("settings.updates", "settings", fixed("Updates"), s.handlePutUpdateSettings)))
	mux.HandleFunc("POST /api/welcome/seen", s.requireUser(s.handleWelcomeSeen))
	mux.HandleFunc("GET /api/api-tokens", s.requireUser(s.handleListAPITokens))
	mux.HandleFunc("POST /api/api-tokens", s.requireUser(s.handleCreateAPIToken))
	mux.HandleFunc("DELETE /api/api-tokens/{id}", s.requireUser(s.handleRevokeAPIToken))
	mux.HandleFunc("GET /api/dashboard", s.requireUser(s.handleDashboard))
	mux.HandleFunc("GET /api/activity", s.requireUser(s.handleListActivity))
	mux.HandleFunc("GET /api/audit", s.requireUser(s.handleListAudit))
	mux.HandleFunc("GET /api/audit/mine", s.requireUser(s.handleListAudit))
	mux.HandleFunc("GET /api/audit/export", s.requireAdmin(s.handleExportAudit))
	mux.HandleFunc("GET /api/hosts/{id}/audit", s.requireUser(s.handleHostAudit))
	mux.HandleFunc("GET /api/settings/detect", s.requireAdmin(s.handleGetDetectInterval))
	mux.HandleFunc("PUT /api/settings/detect", s.requireAdmin(s.audited("settings.detect", "settings", fixed("Check interval"), s.handlePutDetectInterval)))
	mux.HandleFunc("GET /api/settings/audit", s.requireAdmin(s.handleGetAuditSettings))
	mux.HandleFunc("PUT /api/settings/audit", s.requireAdmin(s.audited("settings.audit", "settings", fixed("Audit log"), s.handlePutAuditSettings)))
	mux.HandleFunc("GET /api/sessions", s.requireUser(s.handleListSessions))
	mux.HandleFunc("DELETE /api/sessions/{id}", s.requireUser(s.handleRevokeSession))
	mux.HandleFunc("POST /api/sessions/revoke-others", s.requireUser(s.audited("auth.sessions_revoked", "user", fixed("other devices"), s.handleRevokeOtherSessions)))
	mux.HandleFunc("POST /api/sessions/revoke-all", s.requireUser(s.audited("auth.sessions_revoked", "user", fixed("all devices"), s.handleRevokeAllSessions)))
	mux.HandleFunc("PATCH /api/profile", s.requireUser(s.handleUpdateProfile))
	mux.HandleFunc("PUT /api/profile/theme", s.requireUser(s.handleSetTheme))
	mux.HandleFunc("POST /api/profile/password", s.requireUser(s.handleChangePassword))
	mux.HandleFunc("GET /api/profile/passkeys", s.requireUser(s.handleListPasskeys))
	mux.HandleFunc("POST /api/profile/passkeys/begin", s.requireUser(s.handlePasskeyBegin))
	mux.HandleFunc("POST /api/profile/passkeys/finish", s.requireUser(s.handlePasskeyFinish))
	mux.HandleFunc("POST /api/profile/passkeys/{id}/remove", s.requireUser(s.handleRemovePasskey))
	mux.HandleFunc("GET /api/profile/totp", s.requireUser(s.handleTOTPStatus))
	mux.HandleFunc("POST /api/profile/totp/setup", s.requireUser(s.handleTOTPSetup))
	mux.HandleFunc("POST /api/profile/totp/enable", s.requireUser(s.handleTOTPEnable))
	mux.HandleFunc("POST /api/profile/totp/disable", s.requireUser(s.handleTOTPDisable))
	mux.HandleFunc("POST /api/profile/totp/recovery", s.requireUser(s.handleTOTPRecovery))
	mux.HandleFunc("GET /api/settings/instance", s.requireAdmin(s.handleGetInstance))
	mux.HandleFunc("PUT /api/settings/instance", s.requireAdmin(s.audited("settings.instance", "settings", fixed("Instance"), s.handlePutInstance)))
	mux.HandleFunc("GET /api/gravatar", s.handleGravatarPreview)
	mux.HandleFunc("GET /api/avatar/{id}", s.requireUser(s.handleAvatar))

	mux.HandleFunc("GET /api/providers/kinds", s.requireUser(s.handleProviderKinds))
	mux.HandleFunc("GET /api/providers", s.requireUser(s.handleListProviders))
	mux.HandleFunc("POST /api/providers", s.requireUser(s.handleCreateProvider))
	mux.HandleFunc("GET /api/providers/{id}", s.requireUser(s.handleGetProvider))
	mux.HandleFunc("PUT /api/providers/{id}", s.requireUser(s.handleUpdateProvider))
	mux.HandleFunc("DELETE /api/providers/{id}", s.requireUser(s.handleDeleteProvider))
	mux.HandleFunc("GET /api/hosts", s.requireUser(s.handleListHosts))
	mux.HandleFunc("POST /api/hosts", s.requireUser(s.handleCreateHost))
	mux.HandleFunc("DELETE /api/hosts/{id}", s.requireUser(s.handleDeleteHost))
	mux.HandleFunc("POST /api/hosts/sync", s.requireUser(s.handleSyncHosts))
	mux.HandleFunc("POST /api/hosts/bulk-delete", s.requireUser(s.handleBulkDeleteHosts))
	mux.HandleFunc("POST /api/ip/recheck", s.requireUser(s.handleRecheckIP))
	mux.HandleFunc("GET /api/hosts/{id}/members", s.requireUser(s.handleListMembers))
	mux.HandleFunc("PUT /api/hosts/{id}/members", s.requireUser(s.handleSetMember))
	mux.HandleFunc("DELETE /api/hosts/{id}/members/{userId}", s.requireUser(s.handleRemoveMember))
	mux.HandleFunc("GET /api/hosts/{id}/tokens", s.requireUser(s.handleListTokens))
	mux.HandleFunc("POST /api/hosts/{id}/tokens", s.requireUser(s.handleCreateToken))
	mux.HandleFunc("DELETE /api/tokens/{id}", s.requireUser(s.handleRevokeToken))
	mux.HandleFunc("GET /api/records", s.requireUser(s.handleListRecords))
	mux.HandleFunc("POST /api/records", s.requireUser(s.handleCreateRecord))
	mux.HandleFunc("DELETE /api/records/{id}", s.requireUser(s.handleDeleteRecord))

	// Push endpoints authenticate with host tokens, not sessions.
	mux.HandleFunc("GET /nic/update", s.handleDyndns2)
	mux.HandleFunc("GET /hook/{token}", s.handleWebhook)
	mux.HandleFunc("POST /hook/{token}", s.handleWebhook)
	mux.HandleFunc("GET /trigger", s.handleTrigger)
	mux.HandleFunc("POST /trigger", s.handleTrigger)
	mux.HandleFunc("GET /trigger/{token}", s.handleTrigger)
	mux.HandleFunc("POST /trigger/{token}", s.handleTrigger)
	mux.HandleFunc("GET /hook", s.handleWebhook)
	mux.HandleFunc("POST /hook", s.handleWebhook)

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
