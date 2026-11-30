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
		Postgres:   services.NewPostgresService(conn, cipher, cfg.PostgresDSN, true),
		Redis:      services.NewRedisService(cfg.RedisAddr, "", true),
		Supervisor: services.NewSupervisorService(conn, cfg.SupervisorDir, sysMgr, cfg.SitesDir, true),
		Cron:       services.NewCronService(conn, cfg.CronFilePath, cfg.SitesDir, sysMgr),
		PHP:        services.NewPHPService(conn, cfg.PHPBaseDir, true),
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

	// 5. Verify monitor snapshot
	r = authedReq(http.MethodGet, "/api/monitor/snapshot", nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("monitor snapshot status=%d", r.StatusCode)
	}
	r.Body.Close()
}
