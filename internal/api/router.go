package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"larapanel/internal/auth"
	"larapanel/internal/caddy"
	"larapanel/internal/config"
	"larapanel/internal/crypto"
	"larapanel/internal/deploy"
	"larapanel/internal/fpm"
	"larapanel/internal/model"
	"larapanel/internal/monitor"
	"larapanel/internal/services"
	"larapanel/internal/sysuser"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type ctxKey string

const ctxUserKey ctxKey = "auth_user"

// Server wires all HTTP + WebSocket routes, services, and embedded SPA assets.
type Server struct {
	cfg        *config.Config
	db         *sql.DB
	cipher     *crypto.Cipher
	authSvc    *auth.Service
	cfVerifier *auth.CFAccessVerifier
	caddy      *caddy.Client
	fpm        *fpm.Manager
	sysUser    *sysuser.Manager
	envSvc     *services.EnvService
	artisan    *services.ArtisanService
	pgSvc      *services.PostgresService
	mariaSvc   *services.MariaDBService
	redisSvc   *services.RedisService
	supSvc     *services.SupervisorService
	cronSvc    *services.CronService
	phpSvc     *services.PHPService
	logSvc     *services.LogService
	storageSvc *services.StorageService
	deployer   *deploy.Deployer
	logHub     *deploy.LogHub
	monitor    *monitor.Collector
	spaHandler http.Handler
}

// Deps bundles dependencies for constructing the API Server.
type Deps struct {
	Config     *config.Config
	DB         *sql.DB
	Cipher     *crypto.Cipher
	Auth       *auth.Service
	CFVerifier *auth.CFAccessVerifier
	Caddy      *caddy.Client
	FPM        *fpm.Manager
	SysUser    *sysuser.Manager
	Env        *services.EnvService
	Artisan    *services.ArtisanService
	Postgres   *services.PostgresService
	MariaDB    *services.MariaDBService
	Redis      *services.RedisService
	Supervisor *services.SupervisorService
	Cron       *services.CronService
	PHP        *services.PHPService
	Logs       *services.LogService
	Storage    *services.StorageService
	Deployer   *deploy.Deployer
	LogHub     *deploy.LogHub
	Monitor    *monitor.Collector
	SPAHandler http.Handler
}

// NewServer constructs an API Server.
func NewServer(d Deps) *Server {
	s := &Server{
		cfg:        d.Config,
		db:         d.DB,
		cipher:     d.Cipher,
		authSvc:    d.Auth,
		cfVerifier: d.CFVerifier,
		caddy:      d.Caddy,
		fpm:        d.FPM,
		sysUser:    d.SysUser,
		envSvc:     d.Env,
		artisan:    d.Artisan,
		pgSvc:      d.Postgres,
		mariaSvc:   d.MariaDB,
		redisSvc:   d.Redis,
		supSvc:     d.Supervisor,
		cronSvc:    d.Cron,
		phpSvc:     d.PHP,
		logSvc:     d.Logs,
		storageSvc: d.Storage,
		deployer:   d.Deployer,
		logHub:     d.LogHub,
		monitor:    d.Monitor,
		spaHandler: d.SPAHandler,
	}
	s.loadCFAccessFromSettings()
	return s
}

func (s *Server) loadCFAccessFromSettings() {
	var team, aud string
	_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = 'cf_access_team'`).Scan(&team)
	_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = 'cf_access_aud'`).Scan(&aud)
	if team == "" {
		team = s.cfg.CFAccessTeam
	}
	if aud == "" {
		aud = s.cfg.CFAccessAUD
	}
	if team != "" && aud != "" {
		s.cfVerifier.Configure(team, aud)
	}
}

// Router builds the Chi HTTP router.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(s.securityHeaders)

	r.Route("/api", func(api chi.Router) {
		// Public auth & webhook endpoints
		api.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		})
		api.Get("/auth/status", s.handleAuthStatus)
		api.Post("/auth/setup", s.handleAuthSetup)
		api.Post("/auth/login", s.handleAuthLogin)
		api.Post("/auth/logout", s.handleAuthLogout)
		api.Post("/webhooks/git/{slug}", s.handleGitWebhook)

		// Authenticated endpoints
		api.Group(func(priv chi.Router) {
			priv.Use(s.requireAuth)
			priv.Use(s.requireSameOrigin)

			priv.Get("/auth/me", s.handleAuthMe)

			// Monitor
			priv.Get("/monitor/snapshot", s.handleMonitorSnapshot)
			priv.Get("/ws/monitor", s.handleWSMonitor)

			// Sites
			priv.Get("/sites", s.handleListSites)
			priv.Post("/sites", s.handleCreateSite)
			priv.Get("/sites/{id}", s.handleGetSite)
			priv.Put("/sites/{id}", s.handleUpdateSite)
			priv.Delete("/sites/{id}", s.handleDeleteSite)
			priv.Post("/sites/{id}/webhook-secret", s.handleRotateWebhookSecret)

			// Deployments & Rollback
			priv.Get("/sites/{id}/deployments", s.handleListDeployments)
			priv.Post("/sites/{id}/deploy", s.handleTriggerDeploy)
			priv.Post("/sites/{id}/rollback/{deployId}", s.handleRollback)
			priv.Get("/deployments/{deployId}/log", s.handleDeploymentLog)
			priv.Get("/ws/deployments/{deployId}", s.handleWSDeploymentLog)

			// .env & Artisan
			priv.Get("/sites/{id}/env", s.handleGetEnv)
			priv.Put("/sites/{id}/env", s.handleUpdateEnv)
			priv.Get("/sites/{id}/env/revisions", s.handleListEnvRevisions)
			priv.Post("/sites/{id}/env/restore/{revId}", s.handleRestoreEnvRevision)
			priv.Post("/sites/{id}/artisan", s.handleRunArtisan)

			// Queue Workers & Scheduler
			priv.Get("/sites/{id}/workers", s.handleListWorkers)
			priv.Post("/sites/{id}/workers", s.handleSaveWorker)
			priv.Put("/sites/{id}/workers/{workerId}", s.handleSaveWorker)
			priv.Delete("/sites/{id}/workers/{workerId}", s.handleDeleteWorker)
			priv.Post("/sites/{id}/workers/{workerId}/{action}", s.handleControlWorker)
			priv.Get("/sites/{id}/workers/{workerId}/log", s.handleWorkerLog)
			priv.Post("/sites/{id}/scheduler", s.handleToggleScheduler)
			priv.Get("/sites/{id}/scheduler/log", s.handleSchedulerLog)
			priv.Get("/sites/{id}/nightwatch", s.handleGetNightwatch)
			priv.Post("/sites/{id}/nightwatch", s.handleConfigureNightwatch)
			priv.Post("/sites/{id}/nightwatch/{action}", s.handleControlNightwatch)
			priv.Get("/sites/{id}/nightwatch/log", s.handleNightwatchLog)

			// Built-in Site Logs & Error Viewer
			priv.Get("/sites/{id}/logs", s.handleListSiteLogs)
			priv.Get("/sites/{id}/logs/entries", s.handleGetSiteLogEntries)
			priv.Get("/sites/{id}/logs/download", s.handleDownloadSiteLog)
			priv.Post("/sites/{id}/logs/clear", s.handleClearSiteLog)

			// Built-in Per-Site Storage Viewer
			priv.Get("/sites/{id}/storage", s.handleListStorage)
			priv.Get("/sites/{id}/storage/preview", s.handlePreviewStorageFile)
			priv.Get("/sites/{id}/storage/file", s.handleServeStorageFile)
			priv.Post("/sites/{id}/storage/upload", s.handleUploadStorageFile)
			priv.Post("/sites/{id}/storage/mkdir", s.handleMkdirStorage)
			priv.Delete("/sites/{id}/storage", s.handleDeleteStorage)

			// PostgreSQL & Redis
			priv.Get("/databases", s.handleListDatabases)
			priv.Post("/databases", s.handleCreateDatabase)
			priv.Delete("/databases/{dbId}", s.handleDeleteDatabase)
			priv.Post("/databases/{dbId}/inject-env", s.handleInjectDatabaseEnv)
			priv.Get("/databases/{dbId}/backups", s.handleListBackups)
			priv.Post("/databases/{dbId}/backups", s.handleCreateBackup)
			priv.Get("/databases/{dbId}/backups/{filename}", s.handleDownloadBackup)
			priv.Post("/databases/{dbId}/backups/{filename}/restore", s.handleRestoreBackup)
			priv.Delete("/databases/{dbId}/backups/{filename}", s.handleDeleteBackup)
			priv.Get("/databases/{dbId}/tables", s.handleListTables)
			priv.Get("/databases/{dbId}/tables/{schema}/{table}", s.handleBrowseTable)
			priv.Post("/databases/{dbId}/query", s.handleQueryDatabase)

			priv.Get("/redis/stats", s.handleRedisStats)
			priv.Post("/redis/flush/{dbIndex}", s.handleRedisFlush)
			priv.Post("/redis/inject-env", s.handleInjectRedisEnv)

			// Settings, PHP Runtimes, API Tokens, Mobile Overview, Caddy Sync & Audit Log
			priv.Get("/mobile/overview", s.handleMobileOverview)
			priv.Get("/tokens", s.handleListAPITokens)
			priv.Post("/tokens", s.handleCreateAPIToken)
			priv.Delete("/tokens/{tokenId}", s.handleDeleteAPIToken)
			priv.Get("/php/versions", s.handleListPHPVersions)
			priv.Post("/php/{version}/install", s.handleInstallPHPVersion)
			priv.Post("/php/{version}/restart", s.handleRestartPHPFPM)
			priv.Get("/settings", s.handleGetSettings)
			priv.Put("/settings", s.handleUpdateSettings)
			priv.Post("/caddy/sync", s.handleSyncCaddy)
			priv.Get("/audit-logs", s.handleListAuditLogs)
		})
	})

	if s.spaHandler != nil {
		r.Handle("/*", s.spaHandler)
	}
	return r
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Check session cookie
		if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
			if user, err := s.authSvc.ValidateSession(cookie.Value); err == nil {
				ctx := context.WithValue(r.Context(), ctxUserKey, user)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}

		// 2. Check Personal API Bearer token (for Flutter / mobile / external monitors)
		if authHdr := r.Header.Get("Authorization"); strings.HasPrefix(authHdr, "Bearer ") {
			rawToken := strings.TrimSpace(strings.TrimPrefix(authHdr, "Bearer "))
			if user, scope, err := s.authSvc.ValidateAPIToken(rawToken); err == nil {
				if scope == "read" && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
					writeError(w, http.StatusForbidden, "api token scope is read-only")
					return
				}
				ctx := context.WithValue(r.Context(), ctxUserKey, user)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}

		// 3. Check optional Cloudflare Access JWT assertion header
		if s.cfVerifier.Enabled() {
			if jwtToken := r.Header.Get("Cf-Access-Jwt-Assertion"); jwtToken != "" {
				if email, err := s.cfVerifier.Verify(r.Context(), jwtToken); err == nil {
					if user, err := s.authSvc.GetUserByEmail(email); err == nil {
						ctx := context.WithValue(r.Context(), ctxUserKey, user)
						next.ServeHTTP(w, r.WithContext(ctx))
						return
					}
				}
			}
		}

		writeError(w, http.StatusUnauthorized, "authentication required")
	})
}

func (s *Server) requireSameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isWS := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			if !isWS {
				next.ServeHTTP(w, r)
				return
			}
		}
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			if s.cfg.PanelOrigin == "" || !strings.EqualFold(strings.TrimRight(origin, "/"), s.cfg.PanelOrigin) {
				writeError(w, http.StatusForbidden, "origin mismatch")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func currentUser(r *http.Request) *auth.User {
	u, _ := r.Context().Value(ctxUserKey).(*auth.User)
	return u
}

func (s *Server) audit(r *http.Request, action, targetType, targetID string, meta any) {
	var uidArg any
	if u := currentUser(r); u != nil {
		uidArg = u.ID
	}
	metaBytes, _ := json.Marshal(meta)
	if len(metaBytes) == 0 {
		metaBytes = []byte("{}")
	}
	_, _ = s.db.Exec(
		`INSERT INTO audit_logs (user_id, action, target_type, target_id, metadata_json, ip_address) VALUES (?, ?, ?, ?, ?, ?)`,
		uidArg, action, targetType, targetID, string(metaBytes), r.RemoteAddr,
	)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}

func parseIDParam(r *http.Request, param string) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, param), 10, 64)
}

// ReconcileRuntime rewrites FPM pools (migrating sockets to versioned paths), reloads installed PHP-FPMs, and syncs Caddy.
func (s *Server) ReconcileRuntime(ctx context.Context) {
	sites, err := s.fetchAllSites()
	if err != nil {
		log.Printf("warn: reconcile load sites failed: %v", err)
		return
	}
	reloaded := make(map[string]bool)
	for _, site := range sites {
		if err := s.sysUser.ApplySitePermissions(site.Slug); err != nil {
			log.Printf("warn: apply permissions for %s: %v", site.Slug, err)
		}
		if curLink, lerr := os.Readlink(filepath.Join(s.sysUser.SiteRoot(site.Slug), "current")); lerr == nil {
			releaseDir := curLink
			if !filepath.IsAbs(releaseDir) {
				releaseDir = filepath.Join(s.sysUser.SiteRoot(site.Slug), curLink)
			}
			if _, serr := os.Stat(releaseDir); serr == nil {
				if err := s.sysUser.ChownRelease(releaseDir, site.Slug); err != nil {
					log.Printf("warn: chown release for %s: %v", site.Slug, err)
				}
			}
		}

		ver := model.NormalizePHPVersion(site.PHPVersion)
		if s.phpSvc != nil && !s.phpSvc.IsInstalled(ver) {
			continue
		}
		if err := s.fpm.WritePool(site); err != nil {
			log.Printf("warn: write fpm pool for %s (php%s): %v", site.Slug, ver, err)
			continue
		}
		reloaded[ver] = true
	}
	for ver := range reloaded {
		if err := s.fpm.Reload(ctx, ver); err != nil {
			log.Printf("warn: reload php%s-fpm: %v", ver, err)
		}
	}
	if err := s.caddy.Sync(ctx, sites); err != nil {
		log.Printf("warn: initial caddy sync failed (will retry on next change): %v", err)
	}
}

// SyncCaddyAll loads all sites from SQLite and pushes the complete Caddy JSON config.
func (s *Server) SyncCaddyAll(ctx context.Context) error {
	sites, err := s.fetchAllSites()
	if err != nil {
		return err
	}
	return s.caddy.Sync(ctx, sites)
}

// StartMonitorLoop keeps CPU sampling primed on a background ticker.
func (s *Server) StartMonitorLoop(ctx context.Context) {
	_ = s.monitor.Collect(ctx)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.monitor.Collect(ctx)
		}
	}
}
