package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"larapanel/internal/auth"
	"larapanel/internal/caddy"
	"larapanel/internal/config"
	"larapanel/internal/crypto"
	"larapanel/internal/db"
	"larapanel/internal/deploy"
	"larapanel/internal/fpm"
	"larapanel/internal/monitor"
	"larapanel/internal/services"
	"larapanel/internal/sysuser"
)

func TestEndToEndDevModeAPI(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		ListenAddr:      "127.0.0.1:0",
		DBPath:          filepath.Join(tmp, "larapanel.db"),
		MasterKeyPath:   filepath.Join(tmp, "master.key"),
		SitesDir:        filepath.Join(tmp, "sites"),
		LogsDir:         filepath.Join(tmp, "logs"),
		BackupsDir:      filepath.Join(tmp, "backups"),
		CaddyAdminURL:   "http://127.0.0.1:2019",
		CaddyConfigPath: filepath.Join(tmp, "caddy.json"),
		PHPBaseDir:      filepath.Join(tmp, "php"),
		FPMPoolDir:      filepath.Join(tmp, "fpm"),
		SupervisorDir:   filepath.Join(tmp, "sup"),
		CronFilePath:    filepath.Join(tmp, "cron"),
		PostgresDSN:     "postgres://larapanel@127.0.0.1:5432/postgres?sslmode=disable",
		RedisAddr:       "127.0.0.1:6379",
		DevMode:         true,
		SecureCookie:    false,
	}

	key, err := crypto.LoadOrGenerateMasterKey(cfg.MasterKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := crypto.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	sysMgr := sysuser.NewManager(cfg.SitesDir, true)
	fpmMgr := fpm.NewManager(cfg.PHPBaseDir, cfg.FPMPoolDir, cfg.SitesDir, true)
	logHub := deploy.NewLogHub()
	srv := NewServer(Deps{
		Config:     cfg,
		DB:         conn,
		Cipher:     cipher,
		Auth:       auth.NewService(conn, false),
		CFVerifier: auth.NewCFAccessVerifier("", ""),
		Caddy:      caddy.NewClient(cfg.CaddyAdminURL, cfg.CaddyConfigPath, cfg.SitesDir, true),
		FPM:        fpmMgr,
		SysUser:    sysMgr,
		Env:        services.NewEnvService(conn, cipher, sysMgr),
		Artisan:    services.NewArtisanService(sysMgr, true),
		Postgres:   services.NewPostgresService(conn, cipher, cfg.PostgresDSN, cfg.BackupsDir, true),
		MariaDB:    services.NewMariaDBService(conn, cipher, "larapanel@tcp(127.0.0.1:3306)/", cfg.BackupsDir, true),
		Redis:      services.NewRedisService(cfg.RedisAddr, "", true),
		Supervisor: services.NewSupervisorService(conn, cfg.SupervisorDir, sysMgr, cfg.SitesDir, true),
		Cron:       services.NewCronService(conn, cfg.CronFilePath, cfg.SitesDir, sysMgr),
		PHP:        services.NewPHPService(conn, cfg.PHPBaseDir, true),
		Logs:       services.NewLogService(sysMgr),
		Storage:    services.NewStorageService(sysMgr),
		Deployer:   deploy.NewDeployer(conn, cfg.LogsDir, sysMgr, fpmMgr, logHub, true),
		LogHub:     logHub,
		Monitor:    monitor.NewCollector(true),
	})

	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	// 1. Setup admin
	setupBody, _ := json.Marshal(map[string]string{
		"email":    "admin@example.com",
		"password": "supersecretpassword",
	})
	resp, err := http.Post(ts.URL+"/api/auth/setup", "application/json", bytes.NewReader(setupBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup failed: status=%v err=%v", resp.StatusCode, err)
	}
	cookies := resp.Cookies()
	resp.Body.Close()

	client := &http.Client{}
	authedReq := func(method, path string, body any) *http.Response {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return r
	}

	// 1b. Verify PHP versions endpoint returns 8.3, 8.4, 8.5
	r := authedReq(http.MethodGet, "/api/php/versions", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("php versions status=%d", r.StatusCode)
	}
	var phpRes struct {
		Versions []services.PHPVersionInfo `json:"versions"`
	}
	_ = json.NewDecoder(r.Body).Decode(&phpRes)
	r.Body.Close()
	if len(phpRes.Versions) != 3 {
		t.Fatalf("expected 3 PHP versions, got %d", len(phpRes.Versions))
	}

	// 2. Create site with PHP 8.4
	r = authedReq(http.MethodPost, "/api/sites", map[string]any{
		"name":        "Acme App",
		"slug":        "acme",
		"domain":      "acme.example.com",
		"repo_url":    "git@github.com:acme/app.git",
		"branch":      "main",
		"php_version": "8.4",
	})
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("create site status=%d", r.StatusCode)
	}
	var createRes struct {
		Site struct {
			ID         int64  `json:"id"`
			PHPVersion string `json:"php_version"`
		} `json:"site"`
	}
	_ = json.NewDecoder(r.Body).Decode(&createRes)
	r.Body.Close()
	if createRes.Site.PHPVersion != "8.4" {
		t.Fatalf("expected php_version=8.4, got %q", createRes.Site.PHPVersion)
	}

	// 2b. Switch site to PHP 8.5
	r = authedReq(http.MethodPut, "/api/sites/1", map[string]any{
		"name":        "Acme App",
		"domain":      "acme.example.com",
		"repo_url":    "git@github.com:acme/app.git",
		"branch":      "main",
		"php_version": "8.5",
	})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("update site php_version status=%d", r.StatusCode)
	}
	r.Body.Close()

	// 3. Create PostgreSQL DB & inject into .env (dev mode)
	r = authedReq(http.MethodPost, "/api/databases", map[string]any{
		"db_name":    "acme_prod",
		"site_id":    createRes.Site.ID,
		"inject_env": true,
		"extensions": []string{"pg_trgm"},
	})
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("create database status=%d", r.StatusCode)
	}
	r.Body.Close()

	// 4. Verify encrypted .env contains DB_CONNECTION=pgsql
	r = authedReq(http.MethodGet, "/api/sites/1/env", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("get env status=%d", r.StatusCode)
	}
	var envRes struct {
		Env struct {
			Content string `json:"content"`
		} `json:"env"`
	}
	_ = json.NewDecoder(r.Body).Decode(&envRes)
	r.Body.Close()
	if !bytes.Contains([]byte(envRes.Env.Content), []byte("DB_CONNECTION=pgsql")) {
		t.Fatalf("expected DB_CONNECTION=pgsql in .env, got:\n%s", envRes.Env.Content)
	}

	// 5. Verify Artisan Web Shell (allowed command + rejected shell escape)
	r = authedReq(http.MethodPost, "/api/sites/1/artisan", map[string]any{
		"command": "php artisan db:seed --class=UserSeeder --force",
	})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("artisan shell status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodPost, "/api/sites/1/artisan", map[string]any{
		"command": "php -r 'system(\"id\");'",
	})
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-artisan php command, got %d", r.StatusCode)
	}
	r.Body.Close()

	// 5b. Verify DB Backup (create, list, download, restore, delete) & DB Viewer (tables, browse, query)
	r = authedReq(http.MethodPost, "/api/databases/1/backups", nil)
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("create backup status=%d", r.StatusCode)
	}
	var bkRes struct {
		Backup struct {
			Filename string `json:"filename"`
		} `json:"backup"`
	}
	_ = json.NewDecoder(r.Body).Decode(&bkRes)
	r.Body.Close()
	if bkRes.Backup.Filename == "" {
		t.Fatalf("expected non-empty backup filename")
	}

	r = authedReq(http.MethodGet, "/api/databases/1/backups", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("list backups status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodGet, "/api/databases/1/backups/"+bkRes.Backup.Filename, nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("download backup status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodPost, "/api/databases/1/backups/"+bkRes.Backup.Filename+"/restore", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("restore backup status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodGet, "/api/databases/1/tables", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("list tables status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodGet, "/api/databases/1/tables/public/users", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("browse table status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodPost, "/api/databases/1/query", map[string]any{
		"sql":       "SELECT 1",
		"read_only": true,
	})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("query db status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodDelete, "/api/databases/1/backups/"+bkRes.Backup.Filename, nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("delete backup status=%d", r.StatusCode)
	}
	r.Body.Close()

	// 5c. Verify built-in site Logs & Errors endpoints
	r = authedReq(http.MethodGet, "/api/sites/1/logs", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("list site logs status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodGet, "/api/sites/1/logs/entries?file=laravel.log&level=ERRORS", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("get site log entries status=%d", r.StatusCode)
	}
	r.Body.Close()

	// 5d. Verify Mobile API Token (create read-only token, call /api/mobile/overview, reject POST, revoke)
	r = authedReq(http.MethodPost, "/api/tokens", map[string]any{
		"name":  "Flutter Pixel",
		"scope": "read",
	})
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("create token status=%d", r.StatusCode)
	}
	var tokRes struct {
		Token struct {
			ID int64 `json:"id"`
		} `json:"token"`
		PlainToken string `json:"plain_token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&tokRes)
	r.Body.Close()
	if tokRes.PlainToken == "" {
		t.Fatalf("expected non-empty plain_token")
	}

	mobileReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/mobile/overview", nil)
	mobileReq.Header.Set("Authorization", "Bearer "+tokRes.PlainToken)
	mr, err := client.Do(mobileReq)
	if err != nil || mr.StatusCode != http.StatusOK {
		t.Fatalf("mobile overview with bearer token failed: status=%v err=%v", mr.StatusCode, err)
	}
	mr.Body.Close()

	// Read-only token must be rejected with 403 on mutating requests
	writeReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/caddy/sync", nil)
	writeReq.Header.Set("Authorization", "Bearer "+tokRes.PlainToken)
	wr, err := client.Do(writeReq)
	if err != nil || wr.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for read-only token on POST, got status=%v err=%v", wr.StatusCode, err)
	}
	wr.Body.Close()

	r = authedReq(http.MethodDelete, "/api/tokens/1", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("revoke token status=%d", r.StatusCode)
	}
	r.Body.Close()

	// Revoked token must return 401
	revokedReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/mobile/overview", nil)
	revokedReq.Header.Set("Authorization", "Bearer "+tokRes.PlainToken)
	rr, err := client.Do(revokedReq)
	if err != nil || rr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked token, got status=%v err=%v", rr.StatusCode, err)
	}
	rr.Body.Close()

	// 5e. Verify Storage Viewer endpoints (list, mkdir, path traversal rejected)
	r = authedReq(http.MethodGet, "/api/sites/1/storage?path=app/public", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("list storage status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodPost, "/api/sites/1/storage/mkdir", map[string]any{
		"path": "app/public",
		"name": "uploads",
	})
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("mkdir storage status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodGet, "/api/sites/1/storage?path=../../.env", nil)
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for storage path traversal, got %d", r.StatusCode)
	}
	r.Body.Close()

	// 5f. Verify Nightwatch Agent Supervisor configuration + .env injection
	r = authedReq(http.MethodPost, "/api/sites/1/nightwatch", map[string]any{
		"enabled":    true,
		"port":       2407,
		"token":      "nw_test_secret_token",
		"inject_env": true,
	})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("configure nightwatch status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodGet, "/api/sites/1/nightwatch", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("get nightwatch status=%d", r.StatusCode)
	}
	r.Body.Close()

	// 5g. Verify MariaDB database create, tables, browse, backup, delete
	r = authedReq(http.MethodPost, "/api/databases", map[string]any{
		"engine":     "mariadb",
		"db_name":    "snipeit_prod",
		"site_id":    createRes.Site.ID,
		"inject_env": false,
	})
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("create mariadb status=%d", r.StatusCode)
	}
	var mariaCreate struct {
		Database struct {
			ID     int64  `json:"id"`
			Engine string `json:"engine"`
		} `json:"database"`
	}
	_ = json.NewDecoder(r.Body).Decode(&mariaCreate)
	r.Body.Close()
	if mariaCreate.Database.Engine != "mariadb" {
		t.Fatalf("expected engine=mariadb, got %q", mariaCreate.Database.Engine)
	}

	r = authedReq(http.MethodGet, "/api/databases/2/tables", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("mariadb list tables status=%d", r.StatusCode)
	}
	r.Body.Close()

	r = authedReq(http.MethodPost, "/api/databases/2/backups", nil)
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("mariadb create backup status=%d", r.StatusCode)
	}
	r.Body.Close()

	// 6. Verify monitor snapshot
	r = authedReq(http.MethodGet, "/api/monitor/snapshot", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("monitor snapshot status=%d", r.StatusCode)
	}
	r.Body.Close()
}
