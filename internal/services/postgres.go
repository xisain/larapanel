package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"larapanel/internal/crypto"
	"larapanel/internal/model"

	"github.com/jackc/pgx/v5"
)

var allowedPGExtensions = map[string]bool{
	"uuid-ossp": true,
	"pg_trgm":   true,
	"citext":    true,
	"hstore":    true,
	"pgcrypto":  true,
	"unaccent":  true,
}

// PostgresStats reports live PostgreSQL 16 instance health.
type PostgresStats struct {
	Available         bool   `json:"available"`
	Version           string `json:"version"`
	ActiveConnections int    `json:"active_connections"`
	MaxConnections    int    `json:"max_connections"`
	TotalSizeBytes    int64  `json:"total_size_bytes"`
	Error             string `json:"error,omitempty"`
}

// PostgresService manages PostgreSQL 16 databases & roles for Laravel apps.
type PostgresService struct {
	db         *sql.DB
	cipher     *crypto.Cipher
	dsn        string
	backupsDir string
	devMode    bool
}

// NewPostgresService constructs a PostgresService.
func NewPostgresService(db *sql.DB, cipher *crypto.Cipher, dsn, backupsDir string, devMode bool) *PostgresService {
	if strings.TrimSpace(backupsDir) == "" {
		backupsDir = "/var/lib/larapanel/backups"
	}
	return &PostgresService{
		db:         db,
		cipher:     cipher,
		dsn:        dsn,
		backupsDir: backupsDir,
		devMode:    devMode,
	}
}

func (s *PostgresService) connect(ctx context.Context, dbName string) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(s.dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	if dbName != "" {
		cfg.Database = dbName
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return pgx.ConnectConfig(cctx, cfg)
}

// Stats returns live PostgreSQL server metrics.
func (s *PostgresService) Stats(ctx context.Context) PostgresStats {
	if s.devMode {
		return PostgresStats{
			Available:         false,
			Version:           "PostgreSQL 16 (dev-mode)",
			ActiveConnections: 0,
			MaxConnections:    60,
			Error:             "dev-mode: live PostgreSQL inspection disabled unless connected",
		}
	}
	conn, err := s.connect(ctx, "")
	if err != nil {
		return PostgresStats{Available: false, Error: err.Error()}
	}
	defer conn.Close(ctx)

	var stats PostgresStats
	stats.Available = true
	_ = conn.QueryRow(ctx, "SHOW server_version").Scan(&stats.Version)
	_ = conn.QueryRow(ctx, "SELECT current_setting('max_connections')::int").Scan(&stats.MaxConnections)
	_ = conn.QueryRow(ctx, "SELECT count(*)::int FROM pg_stat_activity").Scan(&stats.ActiveConnections)
	_ = conn.QueryRow(ctx, "SELECT COALESCE(SUM(pg_database_size(datname)), 0)::bigint FROM pg_database WHERE datistemplate = false").Scan(&stats.TotalSizeBytes)
	return stats
}

// List returns all managed PostgreSQL & MariaDB database records from SQLite (augmented with live PG sizes).
func (s *PostgresService) List(ctx context.Context) ([]model.DatabaseRecord, error) {
	rows, err := s.db.Query(`
		SELECT d.id, d.site_id, COALESCE(s.name, ''), COALESCE(d.engine, 'postgres'), d.db_name, d.db_user, d.encoding, d.extensions_json, d.created_at
		FROM databases d
		LEFT JOIN sites s ON s.id = d.site_id
		ORDER BY d.created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sizes := make(map[string]int64)
	if !s.devMode {
		if conn, err := s.connect(ctx, ""); err == nil {
			if pgRows, qerr := conn.Query(ctx, "SELECT datname, pg_database_size(datname)::bigint FROM pg_database WHERE datistemplate = false"); qerr == nil {
				for pgRows.Next() {
					var name string
					var sz int64
					if pgRows.Scan(&name, &sz) == nil {
						sizes[name] = sz
					}
				}
				pgRows.Close()
			}
			_ = conn.Close(ctx)
		}
	}

	out := make([]model.DatabaseRecord, 0)
	for rows.Next() {
		var r model.DatabaseRecord
		var siteID sql.NullInt64
		var extJSON string
		if err := rows.Scan(&r.ID, &siteID, &r.SiteName, &r.Engine, &r.DBName, &r.DBUser, &r.Encoding, &extJSON, &r.CreatedAt); err != nil {
			return nil, err
		}
		if siteID.Valid {
			v := siteID.Int64
			r.SiteID = &v
		}
		_ = json.Unmarshal([]byte(extJSON), &r.Extensions)
		if r.Extensions == nil {
			r.Extensions = []string{}
		}
		if r.Engine == "postgres" {
			r.SizeBytes = sizes[r.DBName]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LookupEngine returns the engine ("postgres" or "mariadb") for a managed database row.
func (s *PostgresService) LookupEngine(dbID int64) (string, error) {
	var eng string
	if err := s.db.QueryRow(`SELECT COALESCE(engine, 'postgres') FROM databases WHERE id = ?`, dbID).Scan(&eng); err != nil {
		return "", err
	}
	if eng == "" {
		eng = "postgres"
	}
	return eng, nil
}

// Create provisions a PostgreSQL role and database (with role as OWNER), optionally enabling extensions.
func (s *PostgresService) Create(ctx context.Context, dbName, dbUser, password string, siteID *int64, extensions []string) (*model.DatabaseRecord, string, error) {
	dbName = strings.TrimSpace(dbName)
	dbUser = strings.TrimSpace(dbUser)
	if dbUser == "" {
		dbUser = dbName + "_user"
	}
	if err := model.ValidatePGIdentifier(dbName); err != nil {
		return nil, "", fmt.Errorf("db_name: %w", err)
	}
	if err := model.ValidatePGIdentifier(dbUser); err != nil {
		return nil, "", fmt.Errorf("db_user: %w", err)
	}
	if password == "" {
		var err error
		password, err = crypto.RandomPassword(24)
		if err != nil {
			return nil, "", err
		}
	}

	cleanExts := make([]string, 0, len(extensions))
	for _, ext := range extensions {
		e := strings.TrimSpace(ext)
		if e == "" {
			continue
		}
		if !allowedPGExtensions[e] {
			return nil, "", fmt.Errorf("extension %q is not in allowlist", e)
		}
		cleanExts = append(cleanExts, e)
	}

	if !s.devMode {
		conn, err := s.connect(ctx, "")
		if err != nil {
			return nil, "", fmt.Errorf("connect postgres: %w", err)
		}
		defer conn.Close(ctx)

		qUser := pgx.Identifier{dbUser}.Sanitize()
		qDB := pgx.Identifier{dbName}.Sanitize()
		qPass := strings.ReplaceAll(password, "'", "''")

		// Role creation (CREATE ROLE does not support $1 parameters for password in PG DDL).
		if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE ROLE %s WITH LOGIN PASSWORD '%s'", qUser, qPass)); err != nil {
			return nil, "", fmt.Errorf("create role %s: %w", dbUser, err)
		}

		if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s OWNER %s ENCODING 'UTF8'", qDB, qUser)); err != nil {
			_, _ = conn.Exec(ctx, fmt.Sprintf("DROP ROLE IF EXISTS %s", qUser))
			return nil, "", fmt.Errorf("create database %s: %w", dbName, err)
		}
		_, _ = conn.Exec(ctx, fmt.Sprintf("REVOKE ALL ON DATABASE %s FROM PUBLIC", qDB))
		_, _ = conn.Exec(ctx, fmt.Sprintf("GRANT ALL PRIVILEGES ON DATABASE %s TO %s", qDB, qUser))

		if len(cleanExts) > 0 {
			dbConn, err := s.connect(ctx, dbName)
			if err != nil {
				return nil, "", fmt.Errorf("connect new db for extensions: %w", err)
			}
			for _, ext := range cleanExts {
				if _, err := dbConn.Exec(ctx, fmt.Sprintf("CREATE EXTENSION IF NOT EXISTS %s", pgx.Identifier{ext}.Sanitize())); err != nil {
					_ = dbConn.Close(ctx)
					return nil, "", fmt.Errorf("create extension %s: %w", ext, err)
				}
			}
			_ = dbConn.Close(ctx)
		}
	}

	encPass, err := s.cipher.Encrypt(password)
	if err != nil {
		return nil, "", err
	}
	extJSON, _ := json.Marshal(cleanExts)

	var siteArg any
	if siteID != nil {
		siteArg = *siteID
	}
	res, err := s.db.Exec(
		`INSERT INTO databases (site_id, db_name, db_user, db_password_enc, encoding, extensions_json) VALUES (?, ?, ?, ?, 'UTF8', ?)`,
		siteArg, dbName, dbUser, encPass, string(extJSON),
	)
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()

	recs, err := s.List(ctx)
	if err != nil {
		return nil, "", err
	}
	for _, r := range recs {
		if r.ID == id {
			return &r, password, nil
		}
	}
	return nil, password, errors.New("created database record not found")
}

// Credentials returns the decrypted credentials for a managed PostgreSQL database.
func (s *PostgresService) Credentials(id int64) (dbName, dbUser, password string, siteID *int64, err error) {
	var enc string
	var sid sql.NullInt64
	err = s.db.QueryRow(`SELECT db_name, db_user, db_password_enc, site_id FROM databases WHERE id = ?`, id).
		Scan(&dbName, &dbUser, &enc, &sid)
	if err != nil {
		return "", "", "", nil, err
	}
	password, err = s.cipher.Decrypt(enc)
	if err != nil {
		return "", "", "", nil, err
	}
	if sid.Valid {
		v := sid.Int64
		siteID = &v
	}
	return dbName, dbUser, password, siteID, nil
}

// Delete terminates active sessions, drops the PostgreSQL database & role, and deletes the metadata row.
func (s *PostgresService) Delete(ctx context.Context, id int64) error {
	var dbName, dbUser string
	err := s.db.QueryRow(`SELECT db_name, db_user FROM databases WHERE id = ?`, id).Scan(&dbName, &dbUser)
	if err != nil {
		return err
	}

	if !s.devMode {
		conn, err := s.connect(ctx, "")
		if err != nil {
			return fmt.Errorf("connect postgres: %w", err)
		}
		defer conn.Close(ctx)

		_, _ = conn.Exec(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()", dbName)
		if _, err := conn.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s", pgx.Identifier{dbName}.Sanitize())); err != nil {
			return fmt.Errorf("drop database %s: %w", dbName, err)
		}
		if _, err := conn.Exec(ctx, fmt.Sprintf("DROP ROLE IF EXISTS %s", pgx.Identifier{dbUser}.Sanitize())); err != nil {
			return fmt.Errorf("drop role %s: %w", dbUser, err)
		}
	}

	_, err = s.db.Exec(`DELETE FROM databases WHERE id = ?`, id)
	return err
}

// EnvVars returns Laravel .env key/values for this PostgreSQL database.
func (s *PostgresService) EnvVars(dbName, dbUser, password string) map[string]string {
	return map[string]string{
		"DB_CONNECTION": "pgsql",
		"DB_HOST":       "127.0.0.1",
		"DB_PORT":       "5432",
		"DB_DATABASE":   dbName,
		"DB_USERNAME":   dbUser,
		"DB_PASSWORD":   password,
	}
}
