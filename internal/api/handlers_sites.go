package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"larapanel/internal/crypto"
	"larapanel/internal/model"
	"larapanel/internal/services"

	"github.com/go-chi/chi/v5"
)

func (s *Server) fetchAllSites() ([]model.Site, error) {
	rows, err := s.db.Query(`
		SELECT id, name, slug, domain, aliases_json, force_https, repo_url, branch, deploy_key_pub,
		       auto_deploy, php_version, fpm_max_children, fpm_memory_limit_mb, node_build_enabled,
		       node_build_command, run_migrations, keep_releases, current_release, maintenance_mode,
		       maintenance_secret, scheduler_enabled, nightwatch_enabled, nightwatch_port, redis_db_index, status, created_at, updated_at
		FROM sites
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.Site, 0)
	for rows.Next() {
		site, err := scanSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *site)
	}
	return out, rows.Err()
}

func (s *Server) fetchSiteByID(id int64) (*model.Site, error) {
	row := s.db.QueryRow(`
		SELECT id, name, slug, domain, aliases_json, force_https, repo_url, branch, deploy_key_pub,
		       auto_deploy, php_version, fpm_max_children, fpm_memory_limit_mb, node_build_enabled,
		       node_build_command, run_migrations, keep_releases, current_release, maintenance_mode,
		       maintenance_secret, scheduler_enabled, nightwatch_enabled, nightwatch_port, redis_db_index, status, created_at, updated_at
		FROM sites
		WHERE id = ?
	`, id)
	return scanSite(row)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSite(sc rowScanner) (*model.Site, error) {
	var site model.Site
	var aliasesJSON string
	var forceHTTPS, autoDeploy, nodeEnabled, runMig, maintMode, schedEnabled, nwEnabled int
	err := sc.Scan(
		&site.ID, &site.Name, &site.Slug, &site.Domain, &aliasesJSON, &forceHTTPS,
		&site.RepoURL, &site.Branch, &site.DeployKeyPub, &autoDeploy, &site.PHPVersion,
		&site.FPMMaxChildren, &site.FPMMemoryLimitMB, &nodeEnabled, &site.NodeBuildCommand,
		&runMig, &site.KeepReleases, &site.CurrentRelease, &maintMode, &site.MaintenanceSecret,
		&schedEnabled, &nwEnabled, &site.NightwatchPort, &site.RedisDBIndex, &site.Status, &site.CreatedAt, &site.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(aliasesJSON), &site.Aliases)
	if site.Aliases == nil {
		site.Aliases = []string{}
	}
	site.ForceHTTPS = forceHTTPS == 1
	site.AutoDeploy = autoDeploy == 1
	site.NodeBuildEnabled = nodeEnabled == 1
	site.RunMigrations = runMig == 1
	site.MaintenanceMode = maintMode == 1
	site.SchedulerEnabled = schedEnabled == 1
	site.NightwatchEnabled = nwEnabled == 1
	return &site, nil
}

func (s *Server) handleListSites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.fetchAllSites()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": sites})
}

func (s *Server) handleGetSite(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var webhookSecretEnc string
	_ = s.db.QueryRow(`SELECT webhook_secret_enc FROM sites WHERE id = ?`, id).Scan(&webhookSecretEnc)
	webhookSecret, _ := s.cipher.Decrypt(webhookSecretEnc)

	writeJSON(w, http.StatusOK, map[string]any{
		"site":           site,
		"webhook_secret": webhookSecret,
		"webhook_url":    fmt.Sprintf("/api/webhooks/git/%s", site.Slug),
	})
}

func (s *Server) handleCreateSite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name             string   `json:"name"`
		Slug             string   `json:"slug"`
		Domain           string   `json:"domain"`
		Aliases          []string `json:"aliases"`
		ForceHTTPS       *bool    `json:"force_https"`
		RepoURL          string   `json:"repo_url"`
		Branch           string   `json:"branch"`
		AutoDeploy       bool     `json:"auto_deploy"`
		PHPVersion       string   `json:"php_version"`
		FPMMaxChildren   int      `json:"fpm_max_children"`
		FPMMemoryLimitMB int      `json:"fpm_memory_limit_mb"`
		NodeBuildEnabled *bool    `json:"node_build_enabled"`
		RunMigrations    *bool    `json:"run_migrations"`
		KeepReleases     int      `json:"keep_releases"`
		RedisDBIndex     int      `json:"redis_db_index"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Slug = strings.ToLower(strings.TrimSpace(req.Slug))
	if req.Slug == "" && req.Name != "" {
		req.Slug = slugify(req.Name)
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	req.RepoURL = strings.TrimSpace(req.RepoURL)
	if req.Branch == "" {
		req.Branch = "main"
	}
	if req.Name == "" || req.RepoURL == "" {
		writeError(w, http.StatusBadRequest, "name and repo_url are required")
		return
	}
	if err := model.ValidateSlug(req.Slug); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := model.ValidateDomain(req.Domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cleanAliases := make([]string, 0, len(req.Aliases))
	for _, a := range req.Aliases {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" {
			continue
		}
		if err := model.ValidateDomain(a); err != nil {
			writeError(w, http.StatusBadRequest, "alias: "+err.Error())
			return
		}
		cleanAliases = append(cleanAliases, a)
	}

	req.PHPVersion = model.NormalizePHPVersion(req.PHPVersion)
	if err := model.ValidatePHPVersion(req.PHPVersion); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.phpSvc != nil && !s.phpSvc.IsInstalled(req.PHPVersion) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("PHP %s is not installed on this server; install it under Settings first", req.PHPVersion))
		return
	}

	forceHTTPS := true
	if req.ForceHTTPS != nil {
		forceHTTPS = *req.ForceHTTPS
	}
	nodeBuild := true
	if req.NodeBuildEnabled != nil {
		nodeBuild = *req.NodeBuildEnabled
	}
	runMig := true
	if req.RunMigrations != nil {
		runMig = *req.RunMigrations
	}
	if req.FPMMaxChildren <= 0 {
		req.FPMMaxChildren = 6
	}
	if req.FPMMemoryLimitMB <= 0 {
		req.FPMMemoryLimitMB = 128
	}
	if req.KeepReleases <= 0 {
		req.KeepReleases = 5
	}
	if req.RedisDBIndex < 0 || req.RedisDBIndex > 15 {
		req.RedisDBIndex = 0
	}

	pubKey, privPEM, err := crypto.GenerateEd25519Keypair("larapanel-" + req.Slug)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	privEnc, err := s.cipher.Encrypt(privPEM)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	webhookSecret, err := crypto.RandomHex(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	webhookEnc, err := s.cipher.Encrypt(webhookSecret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	aliasesJSON, _ := json.Marshal(cleanAliases)

	res, err := s.db.Exec(`
		INSERT INTO sites (
			name, slug, domain, aliases_json, force_https, repo_url, branch,
			deploy_key_pub, deploy_key_priv_enc, webhook_secret_enc, auto_deploy,
			php_version, fpm_max_children, fpm_memory_limit_mb, node_build_enabled, run_migrations,
			keep_releases, redis_db_index, status
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'active')
	`,
		req.Name, req.Slug, req.Domain, string(aliasesJSON), boolToInt(forceHTTPS), req.RepoURL, req.Branch,
		pubKey, privEnc, webhookEnc, boolToInt(req.AutoDeploy),
		req.PHPVersion, req.FPMMaxChildren, req.FPMMemoryLimitMB, boolToInt(nodeBuild), boolToInt(runMig),
		req.KeepReleases, req.RedisDBIndex,
	)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	siteID, _ := res.LastInsertId()
	site, err := s.fetchSiteByID(siteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if err := s.sysUser.Provision(r.Context(), site.Slug, privPEM); err != nil {
		writeError(w, http.StatusInternalServerError, "provision site directory: "+err.Error())
		return
	}

	starterEnv, err := services.DefaultLaravelEnv(site.Name, site.Domain, site.ForceHTTPS, site.RedisDBIndex, s.cfg.RedisPassword)
	if err == nil {
		var uidPtr *int64
		if u := currentUser(r); u != nil {
			uidPtr = &u.ID
		}
		_, _ = s.envSvc.Save(site.ID, site.Slug, starterEnv, uidPtr)
	}

	if err := s.fpm.WritePool(*site); err != nil {
		writeError(w, http.StatusInternalServerError, "write php-fpm pool: "+err.Error())
		return
	}
	_ = s.fpm.Reload(r.Context(), site.PHPVersion)

	if err := s.SyncCaddyAll(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "sync caddy: "+err.Error())
		return
	}

	s.audit(r, "site.create", "site", site.Slug, map[string]any{"domain": site.Domain})
	writeJSON(w, http.StatusCreated, map[string]any{
		"site":           site,
		"webhook_secret": webhookSecret,
	})
}

func (s *Server) handleUpdateSite(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	existing, err := s.fetchSiteByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var req struct {
		Name             string   `json:"name"`
		Domain           string   `json:"domain"`
		Aliases          []string `json:"aliases"`
		ForceHTTPS       bool     `json:"force_https"`
		RepoURL          string   `json:"repo_url"`
		Branch           string   `json:"branch"`
		AutoDeploy       bool     `json:"auto_deploy"`
		PHPVersion       string   `json:"php_version"`
		FPMMaxChildren   int      `json:"fpm_max_children"`
		FPMMemoryLimitMB int      `json:"fpm_memory_limit_mb"`
		NodeBuildEnabled bool     `json:"node_build_enabled"`
		RunMigrations    bool     `json:"run_migrations"`
		KeepReleases     int      `json:"keep_releases"`
		RedisDBIndex     int      `json:"redis_db_index"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if err := model.ValidateDomain(req.Domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cleanAliases := make([]string, 0, len(req.Aliases))
	for _, a := range req.Aliases {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" {
			continue
		}
		if err := model.ValidateDomain(a); err != nil {
			writeError(w, http.StatusBadRequest, "alias: "+err.Error())
			return
		}
		cleanAliases = append(cleanAliases, a)
	}
	aliasesJSON, _ := json.Marshal(cleanAliases)

	if req.FPMMaxChildren < 1 {
		req.FPMMaxChildren = existing.FPMMaxChildren
	}
	if req.FPMMemoryLimitMB < 32 {
		req.FPMMemoryLimitMB = existing.FPMMemoryLimitMB
	}
	if req.KeepReleases < 1 {
		req.KeepReleases = existing.KeepReleases
	}
	if req.Branch == "" {
		req.Branch = existing.Branch
	}
	if strings.TrimSpace(req.PHPVersion) == "" {
		req.PHPVersion = existing.PHPVersion
	}
	req.PHPVersion = model.NormalizePHPVersion(req.PHPVersion)
	if err := model.ValidatePHPVersion(req.PHPVersion); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.phpSvc != nil && !s.phpSvc.IsInstalled(req.PHPVersion) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("PHP %s is not installed on this server; install it under Settings first", req.PHPVersion))
		return
	}

	_, err = s.db.Exec(`
		UPDATE sites
		SET name=?, domain=?, aliases_json=?, force_https=?, repo_url=?, branch=?, auto_deploy=?,
		    php_version=?, fpm_max_children=?, fpm_memory_limit_mb=?, node_build_enabled=?, run_migrations=?,
		    keep_releases=?, redis_db_index=?, updated_at=CURRENT_TIMESTAMP
		WHERE id=?
	`,
		strings.TrimSpace(req.Name), req.Domain, string(aliasesJSON), boolToInt(req.ForceHTTPS),
		strings.TrimSpace(req.RepoURL), strings.TrimSpace(req.Branch), boolToInt(req.AutoDeploy),
		req.PHPVersion, req.FPMMaxChildren, req.FPMMemoryLimitMB, boolToInt(req.NodeBuildEnabled), boolToInt(req.RunMigrations),
		req.KeepReleases, req.RedisDBIndex, id,
	)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	updated, err := s.fetchSiteByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.fpm.SwitchVersion(r.Context(), existing.PHPVersion, *updated, s.SyncCaddyAll); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.PHPVersion != updated.PHPVersion {
		_ = s.supSvc.ResyncForSite(r.Context(), updated.ID, updated.Slug, updated.PHPVersion)
		if updated.NightwatchEnabled {
			_ = s.supSvc.ConfigureNightwatch(r.Context(), updated.Slug, updated.PHPVersion, true, updated.NightwatchPort)
		}
		_ = s.cronSvc.Sync()
	}
	s.audit(r, "site.update", "site", updated.Slug, map[string]any{"domain": updated.Domain, "php_version": updated.PHPVersion})
	writeJSON(w, http.StatusOK, map[string]any{"site": updated})
}

func (s *Server) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	site, err := s.fetchSiteByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	_ = s.supSvc.DeleteAllForSite(r.Context(), site.ID, site.Slug)
	_ = s.supSvc.ConfigureNightwatch(r.Context(), site.Slug, site.PHPVersion, false, 0)
	_ = s.fpm.DeletePool(site.PHPVersion, site.Slug)
	_ = s.fpm.Reload(r.Context(), site.PHPVersion)
	_ = s.sysUser.Deprovision(r.Context(), site.Slug)

	if _, err := s.db.Exec(`DELETE FROM sites WHERE id = ?`, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.cronSvc.Sync()
	_ = s.SyncCaddyAll(r.Context())

	s.audit(r, "site.delete", "site", site.Slug, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid site id")
		return
	}
	secret, err := crypto.RandomHex(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	enc, err := s.cipher.Encrypt(secret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.db.Exec(`UPDATE sites SET webhook_secret_enc = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, enc, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhook_secret": secret})
}

// handleGitWebhook triggers an auto-deployment when verified by GitHub HMAC-SHA256 or GitLab token.
func (s *Server) handleGitWebhook(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	var id int64
	var secretEnc string
	var autoDeploy int
	err := s.db.QueryRow(`SELECT id, webhook_secret_enc, auto_deploy FROM sites WHERE slug = ?`, slug).
		Scan(&id, &secretEnc, &autoDeploy)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "site not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if autoDeploy != 1 {
		writeError(w, http.StatusForbidden, "auto-deploy disabled for site")
		return
	}

	secret, err := s.cipher.Decrypt(secretEnc)
	if err != nil || secret == "" {
		writeError(w, http.StatusForbidden, "webhook secret not configured")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read body failed")
		return
	}

	authorized := false
	if sig := r.Header.Get("X-Hub-Signature-256"); sig != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		authorized = hmac.Equal([]byte(sig), []byte(expected))
	} else if glToken := r.Header.Get("X-Gitlab-Token"); glToken != "" {
		authorized = subtle.ConstantTimeCompare([]byte(glToken), []byte(secret)) == 1
	}

	if !authorized {
		writeError(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}

	site, err := s.fetchSiteByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dep, err := s.deployer.StartDeployment(*site, "webhook")
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"deployment": dep})
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 28 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
