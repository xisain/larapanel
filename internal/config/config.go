package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds runtime configuration for LaraPanel loaded from environment variables.
type Config struct {
	ListenAddr       string
	DBPath           string
	MasterKeyPath    string
	SitesDir         string
	LogsDir          string
	BackupsDir       string
	CaddyAdminURL    string
	CaddyConfigPath  string
	PHPBaseDir       string
	FPMPoolDir       string
	SupervisorDir    string
	CronFilePath     string
	PostgresDSN      string
	MariaDBDSN       string
	RedisAddr        string
	RedisPassword    string
	CFAccessTeam     string
	CFAccessAUD      string
	PanelOrigin      string
	DevMode          bool
	SecureCookie     bool
}

// Load reads configuration from LARAPANEL_* environment variables with production defaults.
func Load() *Config {
	dataDir := envStr("LARAPANEL_DATA_DIR", "/var/lib/larapanel")
	cfg := &Config{
		ListenAddr:      envStr("LARAPANEL_LISTEN", "127.0.0.1:8080"),
		DBPath:          envStr("LARAPANEL_DB_PATH", filepath.Join(dataDir, "larapanel.db")),
		MasterKeyPath:   envStr("LARAPANEL_MASTER_KEY", "/etc/larapanel/master.key"),
		SitesDir:        envStr("LARAPANEL_SITES_DIR", "/var/www/sites"),
		LogsDir:         envStr("LARAPANEL_LOGS_DIR", filepath.Join(dataDir, "logs")),
		BackupsDir:      envStr("LARAPANEL_BACKUPS_DIR", filepath.Join(dataDir, "backups")),
		CaddyAdminURL:   strings.TrimRight(envStr("LARAPANEL_CADDY_ADMIN", "http://127.0.0.1:2019"), "/"),
		CaddyConfigPath: envStr("LARAPANEL_CADDY_CONFIG", "/etc/caddy/caddy.json"),
		PHPBaseDir:      envStr("LARAPANEL_PHP_BASE_DIR", "/etc/php"),
		FPMPoolDir:      strings.TrimSpace(os.Getenv("LARAPANEL_FPM_POOL_DIR")),
		SupervisorDir:   envStr("LARAPANEL_SUPERVISOR_DIR", "/etc/supervisor/conf.d"),
		CronFilePath:    envStr("LARAPANEL_CRON_PATH", "/etc/cron.d/larapanel-scheduler"),
		PostgresDSN:     envStr("LARAPANEL_PG_DSN", "postgres://larapanel@127.0.0.1:5432/postgres?sslmode=disable"),
		MariaDBDSN:      envStr("LARAPANEL_MARIADB_DSN", "larapanel@tcp(127.0.0.1:3306)/?parseTime=true&timeout=5s"),
		RedisAddr:       envStr("LARAPANEL_REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:   os.Getenv("LARAPANEL_REDIS_PASSWORD"),
		CFAccessTeam:    strings.TrimSpace(os.Getenv("LARAPANEL_CF_TEAM")),
		CFAccessAUD:     strings.TrimSpace(os.Getenv("LARAPANEL_CF_AUD")),
		PanelOrigin:     strings.TrimRight(strings.TrimSpace(os.Getenv("LARAPANEL_ORIGIN")), "/"),
		DevMode:         envBool("LARAPANEL_DEV_MODE", false),
		SecureCookie:    envBool("LARAPANEL_SECURE_COOKIE", true),
	}
	if cfg.DevMode && os.Getenv("LARAPANEL_SECURE_COOKIE") == "" {
		cfg.SecureCookie = false
	}
	return cfg
}

func envStr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
