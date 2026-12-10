package services

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"larapanel/internal/crypto"
	"larapanel/internal/model"

	mysql "github.com/go-sql-driver/mysql"
)

// MariaDBStats reports live MariaDB instance health.
type MariaDBStats struct {
	Available         bool   `json:"available"`
	Version           string `json:"version"`
	ActiveConnections int    `json:"active_connections"`
	MaxConnections    int    `json:"max_connections"`
	TotalSizeBytes    int64  `json:"total_size_bytes"`
	Error             string `json:"error,omitempty"`
}

// MariaDBService manages MariaDB databases, users, backups, and DB viewer queries (ideal for Snipe-IT & MySQL Laravel apps).
type MariaDBService struct {
	db         *sql.DB
	cipher     *crypto.Cipher
	dsn        string
	backupsDir string
	devMode    bool
}

// NewMariaDBService constructs a MariaDBService.
func NewMariaDBService(db *sql.DB, cipher *crypto.Cipher, dsn, backupsDir string, devMode bool) *MariaDBService {
	if strings.TrimSpace(backupsDir) == "" {
		backupsDir = "/var/lib/larapanel/backups"
	}
	return &MariaDBService{
		db:         db,
		cipher:     cipher,
		dsn:        dsn,
		backupsDir: backupsDir,
		devMode:    devMode,
	}
}

func (s *MariaDBService) open(ctx context.Context, dbName string) (*sql.DB, error) {
	cfg, err := mysql.ParseDSN(s.dsn)
	if err != nil {
		return nil, fmt.Errorf("parse mariadb dsn: %w", err)
	}
	if dbName != "" {
		cfg.DBName = dbName
	}
	cfg.Timeout = 5 * time.Second
	cfg.ReadTimeout = 15 * time.Second
	cfg.WriteTimeout = 15 * time.Second
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(2)
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := conn.PingContext(pctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// Stats returns live MariaDB server metrics.
func (s *MariaDBService) Stats(ctx context.Context) MariaDBStats {
	if s.devMode {
		return MariaDBStats{
			Available:      false,
			Version:        "MariaDB 10.11 (dev-mode)",
			MaxConnections: 60,
			Error:          "dev-mode: live MariaDB inspection disabled",
		}
	}
	conn, err := s.open(ctx, "")
	if err != nil {
		return MariaDBStats{Available: false, Error: err.Error()}
	}
	defer conn.Close()

	var st MariaDBStats
	st.Available = true
	_ = conn.QueryRowContext(ctx, "SELECT VERSION()").Scan(&st.Version)
	_ = conn.QueryRowContext(ctx, "SELECT @@max_connections").Scan(&st.MaxConnections)
	var varName string
	_ = conn.QueryRowContext(ctx, "SHOW STATUS LIKE 'Threads_connected'").Scan(&varName, &st.ActiveConnections)
	_ = conn.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(data_length + index_length), 0)
		FROM information_schema.TABLES
		WHERE table_schema NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')
	`).Scan(&st.TotalSizeBytes)
	return st
}

// FillSizes enriches MariaDB database records with live byte sizes.
func (s *MariaDBService) FillSizes(ctx context.Context, records []model.DatabaseRecord) {
	if s.devMode {
		return
	}
	hasMaria := false
	for _, r := range records {
		if r.Engine == "mariadb" {
			hasMaria = true
			break
		}
	}
	if !hasMaria {
		return
	}
	conn, err := s.open(ctx, "")
	if err != nil {
		return
	}
	defer conn.Close()

	sizes := make(map[string]int64)
	rows, err := conn.QueryContext(ctx, `
		SELECT table_schema, COALESCE(SUM(data_length + index_length), 0)
		FROM information_schema.TABLES
		GROUP BY table_schema
	`)
	if err == nil {
		for rows.Next() {
			var name string
			var sz int64
			if rows.Scan(&name, &sz) == nil {
				sizes[name] = sz
			}
		}
		rows.Close()
	}
	for i := range records {
		if records[i].Engine == "mariadb" {
			records[i].SizeBytes = sizes[records[i].DBName]
		}
	}
}

// Create provisions a MariaDB utf8mb4 database and least-privilege user (127.0.0.1 + localhost).
func (s *MariaDBService) Create(ctx context.Context, dbName, dbUser, password string, siteID *int64) (*model.DatabaseRecord, string, error) {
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

	if !s.devMode {
		conn, err := s.open(ctx, "")
		if err != nil {
			return nil, "", fmt.Errorf("connect mariadb: %w", err)
		}
		defer conn.Close()

		qPass := strings.ReplaceAll(password, "'", "''")
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", dbName)); err != nil {
			return nil, "", fmt.Errorf("create database %s: %w", dbName, err)
		}
		for _, host := range []string{"127.0.0.1", "localhost"} {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("CREATE USER IF NOT EXISTS '%s'@'%s' IDENTIFIED BY '%s'", dbUser, host, qPass)); err != nil {
				_, _ = conn.ExecContext(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", dbName))
				return nil, "", fmt.Errorf("create user %s@%s: %w", dbUser, host, err)
			}
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%s'", dbName, dbUser, host)); err != nil {
				return nil, "", fmt.Errorf("grant privileges: %w", err)
			}
		}
		_, _ = conn.ExecContext(ctx, "FLUSH PRIVILEGES")
	}

	encPass, err := s.cipher.Encrypt(password)
	if err != nil {
		return nil, "", err
	}
	var siteArg any
	if siteID != nil {
		siteArg = *siteID
	}
	res, err := s.db.Exec(
		`INSERT INTO databases (site_id, engine, db_name, db_user, db_password_enc, encoding, extensions_json) VALUES (?, 'mariadb', ?, ?, ?, 'utf8mb4', '[]')`,
		siteArg, dbName, dbUser, encPass,
	)
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()

	rec := &model.DatabaseRecord{
		ID:         id,
		SiteID:     siteID,
		Engine:     "mariadb",
		DBName:     dbName,
		DBUser:     dbUser,
		Encoding:   "utf8mb4",
		Extensions: []string{},
		CreatedAt:  time.Now().UTC(),
	}
	return rec, password, nil
}

// Delete drops the MariaDB database and users and deletes the metadata row.
func (s *MariaDBService) Delete(ctx context.Context, id int64) error {
	var dbName, dbUser string
	if err := s.db.QueryRow(`SELECT db_name, db_user FROM databases WHERE id = ?`, id).Scan(&dbName, &dbUser); err != nil {
		return err
	}
	if !s.devMode {
		conn, err := s.open(ctx, "")
		if err != nil {
			return fmt.Errorf("connect mariadb: %w", err)
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", dbName)); err != nil {
			return fmt.Errorf("drop database %s: %w", dbName, err)
		}
		for _, host := range []string{"127.0.0.1", "localhost"} {
			_, _ = conn.ExecContext(ctx, fmt.Sprintf("DROP USER IF EXISTS '%s'@'%s'", dbUser, host))
		}
		_, _ = conn.ExecContext(ctx, "FLUSH PRIVILEGES")
	}
	_, err := s.db.Exec(`DELETE FROM databases WHERE id = ?`, id)
	return err
}

// EnvVars returns Laravel / Snipe-IT .env variables for MariaDB.
func (s *MariaDBService) EnvVars(dbName, dbUser, password string) map[string]string {
	return map[string]string{
		"DB_CONNECTION": "mysql",
		"DB_HOST":       "127.0.0.1",
		"DB_PORT":       "3306",
		"DB_DATABASE":   dbName,
		"DB_USERNAME":   dbUser,
		"DB_PASSWORD":   password,
	}
}

func (s *MariaDBService) lookupDBName(dbID int64) (string, error) {
	var dbName string
	if err := s.db.QueryRow(`SELECT db_name FROM databases WHERE id = ?`, dbID).Scan(&dbName); err != nil {
		return "", err
	}
	return dbName, nil
}

func (s *MariaDBService) backupDirFor(dbName string) string {
	return filepath.Join(s.backupsDir, dbName)
}

// ListBackups lists .sql.gz backups for a MariaDB database.
func (s *MariaDBService) ListBackups(dbID int64) ([]BackupInfo, error) {
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.backupDirFor(dbName))
	if os.IsNotExist(err) {
		return []BackupInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]BackupInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql.gz") {
			continue
		}
		if info, err := e.Info(); err == nil {
			out = append(out, BackupInfo{Filename: e.Name(), SizeBytes: info.Size(), CreatedAt: info.ModTime().UTC()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// CreateBackup runs mysqldump/mariadb-dump piped into gzip to create a .sql.gz snapshot.
func (s *MariaDBService) CreateBackup(ctx context.Context, dbID int64) (*BackupInfo, error) {
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	dir := s.backupDirFor(dbName)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	filename := fmt.Sprintf("%s-%s.sql.gz", dbName, time.Now().UTC().Format("20060102-150405"))
	finalPath := filepath.Join(dir, filename)
	tmpPath := finalPath + ".tmp"

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = f.Close(); _ = os.Remove(tmpPath) }
	gz := gzip.NewWriter(f)

	if s.devMode {
		_, _ = fmt.Fprintf(gz, "-- LaraPanel dev-mode MariaDB backup for %s\nSELECT 1;\n", dbName)
	} else {
		cfg, err := mysql.ParseDSN(s.dsn)
		if err != nil {
			cleanup()
			return nil, err
		}
		host, port := splitHostPort(cfg.Addr, "127.0.0.1", "3306")
		dumpBin := "mysqldump"
		if _, err := exec.LookPath("mariadb-dump"); err == nil {
			dumpBin = "mariadb-dump"
		}
		dctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(dctx, dumpBin,
			"--single-transaction", "--routines", "--triggers", "--add-drop-table",
			"-h", host, "-P", port, "-u", cfg.User, dbName,
		)
		cmd.Env = append(os.Environ(), "MYSQL_PWD="+cfg.Passwd)
		var stderr bytes.Buffer
		cmd.Stdout = gz
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			_ = gz.Close()
			cleanup()
			return nil, fmt.Errorf("%s failed: %w (%s)", dumpBin, err, strings.TrimSpace(stderr.String()))
		}
	}
	if err := gz.Close(); err != nil {
		cleanup()
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	info, err := os.Stat(finalPath)
	if err != nil {
		return nil, err
	}
	return &BackupInfo{Filename: filename, SizeBytes: info.Size(), CreatedAt: info.ModTime().UTC()}, nil
}

// BackupFilePath validates filename and returns the absolute path.
func (s *MariaDBService) BackupFilePath(dbID int64, filename string) (string, error) {
	if !backupFileRegex.MatchString(filename) {
		return "", fmt.Errorf("invalid backup filename %q", filename)
	}
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return "", err
	}
	p := filepath.Join(s.backupDirFor(dbName), filename)
	if _, err := os.Stat(p); err != nil {
		return "", err
	}
	return p, nil
}

// DeleteBackup removes a backup file from disk.
func (s *MariaDBService) DeleteBackup(dbID int64, filename string) error {
	p, err := s.BackupFilePath(dbID, filename)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// RestoreBackup decompresses a .sql.gz backup and pipes it into mariadb/mysql.
func (s *MariaDBService) RestoreBackup(ctx context.Context, dbID int64, filename string) error {
	p, err := s.BackupFilePath(dbID, filename)
	if err != nil {
		return err
	}
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return err
	}
	if s.devMode {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	cfg, err := mysql.ParseDSN(s.dsn)
	if err != nil {
		return err
	}
	host, port := splitHostPort(cfg.Addr, "127.0.0.1", "3306")
	bin := "mysql"
	if _, err := exec.LookPath("mariadb"); err == nil {
		bin = "mariadb"
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(rctx, bin, "-h", host, "-P", port, "-u", cfg.User, dbName)
	cmd.Env = append(os.Environ(), "MYSQL_PWD="+cfg.Passwd)
	cmd.Stdin = gz
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s restore failed: %w (%s)", bin, err, strings.TrimSpace(out.String()))
	}
	return nil
}

// ListTables returns tables in a MariaDB database.
func (s *MariaDBService) ListTables(ctx context.Context, dbID int64) ([]PGTableInfo, error) {
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	if s.devMode {
		return []PGTableInfo{
			{Schema: dbName, Name: "assets", EstRows: 25, TotalBytes: 49152},
			{Schema: dbName, Name: "users", EstRows: 10, TotalBytes: 16384},
		}, nil
	}
	conn, err := s.open(ctx, dbName)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	rows, err := conn.QueryContext(ctx, `
		SELECT table_schema, table_name, COALESCE(table_rows, 0), COALESCE(data_length + index_length, 0)
		FROM information_schema.TABLES
		WHERE table_schema = ?
		ORDER BY table_name ASC
	`, dbName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PGTableInfo, 0)
	for rows.Next() {
		var t PGTableInfo
		if err := rows.Scan(&t.Schema, &t.Name, &t.EstRows, &t.TotalBytes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// BrowseTable returns column definitions and paginated rows for a MariaDB table.
func (s *MariaDBService) BrowseTable(ctx context.Context, dbID int64, schema, table string, limit, offset int) (*PGTableRows, error) {
	if !pgIdentViewerRegex.MatchString(table) {
		return nil, errors.New("invalid table name")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	if s.devMode {
		return &PGTableRows{
			Schema: dbName,
			Table:  table,
			Columns: []PGColumnInfo{
				{Name: "id", DataType: "bigint", IsNullable: false},
				{Name: "name", DataType: "varchar", IsNullable: false},
			},
			Rows:       [][]any{{1, "Snipe-IT Laptop #01"}},
			TotalRows:  1,
			Limit:      limit,
			Offset:     offset,
			DurationMS: 2,
		}, nil
	}
	conn, err := s.open(ctx, dbName)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	start := time.Now()
	var exists int
	if err := conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.TABLES WHERE table_schema = ? AND table_name = ?`,
		dbName, table,
	).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, fmt.Errorf("table %s.%s not found", dbName, table)
	}

	colRows, err := conn.QueryContext(ctx, `
		SELECT column_name, data_type, is_nullable, COALESCE(column_default, '')
		FROM information_schema.COLUMNS
		WHERE table_schema = ? AND table_name = ?
		ORDER BY ordinal_position ASC
	`, dbName, table)
	if err != nil {
		return nil, err
	}
	cols := make([]PGColumnInfo, 0)
	for colRows.Next() {
		var c PGColumnInfo
		var nullable string
		if err := colRows.Scan(&c.Name, &c.DataType, &nullable, &c.DefaultVal); err != nil {
			colRows.Close()
			return nil, err
		}
		c.IsNullable = nullable == "YES"
		cols = append(cols, c)
	}
	colRows.Close()

	var total int64
	if err := conn.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM `%s`.`%s`", dbName, table)).Scan(&total); err != nil {
		return nil, err
	}

	dataRows, err := conn.QueryContext(ctx, fmt.Sprintf("SELECT * FROM `%s`.`%s` LIMIT ? OFFSET ?", dbName, table), limit, offset)
	if err != nil {
		return nil, err
	}
	defer dataRows.Close()

	rowsOut, _, err := scanGenericRows(dataRows, limit)
	if err != nil {
		return nil, err
	}
	return &PGTableRows{
		Schema:     dbName,
		Table:      table,
		Columns:    cols,
		Rows:       rowsOut,
		TotalRows:  total,
		Limit:      limit,
		Offset:     offset,
		DurationMS: time.Since(start).Milliseconds(),
	}, nil
}

// RunQuery executes a SQL query against a MariaDB database (default read-only, 15s timeout, max 200 rows).
func (s *MariaDBService) RunQuery(ctx context.Context, dbID int64, sqlText string, readOnly bool) (*PGQueryResult, error) {
	sqlText = strings.TrimSpace(sqlText)
	if sqlText == "" {
		return nil, errors.New("SQL query cannot be empty")
	}
	if len(sqlText) > 20000 {
		return nil, errors.New("SQL query too long (max 20 KB)")
	}
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	if s.devMode {
		return &PGQueryResult{
			Columns:    []string{"result"},
			Rows:       [][]any{{"[dev-mode] mariadb query: " + sqlText}},
			RowCount:   1,
			CommandTag: "SELECT 1",
			DurationMS: 2,
		}, nil
	}
	conn, err := s.open(ctx, dbName)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	tx, err := conn.BeginTx(qctx, &sql.TxOptions{ReadOnly: readOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(qctx, sqlText)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	colNames, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	outRows, truncated, err := scanGenericRows(rows, 200)
	if err != nil {
		return nil, err
	}
	if !readOnly {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	return &PGQueryResult{
		Columns:    colNames,
		Rows:       outRows,
		RowCount:   len(outRows),
		Truncated:  truncated,
		CommandTag: fmt.Sprintf("OK (%d rows)", len(outRows)),
		DurationMS: time.Since(start).Milliseconds(),
	}, nil
}

func scanGenericRows(rows *sql.Rows, maxRows int) ([][]any, bool, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, false, err
	}
	out := make([][]any, 0)
	truncated := false
	for rows.Next() {
		if len(out) >= maxRows {
			truncated = true
			break
		}
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, false, err
		}
		row := make([]any, len(cols))
		for i, v := range raw {
			switch x := v.(type) {
			case nil:
				row[i] = nil
			case []byte:
				row[i] = string(x)
			case time.Time:
				row[i] = x.Format(time.RFC3339)
			default:
				row[i] = x
			}
		}
		out = append(out, row)
	}
	return out, truncated, rows.Err()
}

func splitHostPort(addr, defHost, defPort string) (string, string) {
	if addr == "" {
		return defHost, defPort
	}
	if idx := strings.LastIndex(addr, ":"); idx > 0 {
		return addr[:idx], addr[idx+1:]
	}
	return addr, defPort
}
