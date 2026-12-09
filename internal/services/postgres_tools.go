package services

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	pgIdentViewerRegex = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)
	backupFileRegex    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}-\d{8}-\d{6}\.sql\.gz$`)
)

// BackupInfo describes a compressed PostgreSQL .sql.gz backup file on disk.
type BackupInfo struct {
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// PGTableInfo describes a table in a PostgreSQL database.
type PGTableInfo struct {
	Schema     string `json:"schema"`
	Name       string `json:"name"`
	EstRows    int64  `json:"est_rows"`
	TotalBytes int64  `json:"total_bytes"`
}

// PGColumnInfo describes a column in a PostgreSQL table.
type PGColumnInfo struct {
	Name       string `json:"name"`
	DataType   string `json:"data_type"`
	IsNullable bool   `json:"is_nullable"`
	DefaultVal string `json:"default_val,omitempty"`
}

// PGTableRows holds paginated table rows and schema metadata.
type PGTableRows struct {
	Schema     string           `json:"schema"`
	Table      string           `json:"table"`
	Columns    []PGColumnInfo   `json:"columns"`
	Rows       [][]any          `json:"rows"`
	TotalRows  int64            `json:"total_rows"`
	Limit      int              `json:"limit"`
	Offset     int              `json:"offset"`
	DurationMS int64            `json:"duration_ms"`
}

// PGQueryResult holds results from executing an ad-hoc SQL query in the DB viewer.
type PGQueryResult struct {
	Columns    []string `json:"columns"`
	Rows       [][]any  `json:"rows"`
	RowCount   int      `json:"row_count"`
	Truncated  bool     `json:"truncated"`
	CommandTag string   `json:"command_tag"`
	DurationMS int64    `json:"duration_ms"`
}

func (s *PostgresService) lookupDBName(dbID int64) (string, error) {
	var dbName string
	if err := s.db.QueryRow(`SELECT db_name FROM databases WHERE id = ?`, dbID).Scan(&dbName); err != nil {
		return "", err
	}
	return dbName, nil
}

func (s *PostgresService) backupDirFor(dbName string) string {
	return filepath.Join(s.backupsDir, dbName)
}

// ListBackups lists .sql.gz backups for a managed database, newest first.
func (s *PostgresService) ListBackups(dbID int64) ([]BackupInfo, error) {
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	dir := s.backupDirFor(dbName)
	entries, err := os.ReadDir(dir)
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
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		out = append(out, BackupInfo{
			Filename:  e.Name(),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// CreateBackup runs pg_dump piped into gzip to create a .sql.gz backup.
func (s *PostgresService) CreateBackup(ctx context.Context, dbID int64) (*BackupInfo, error) {
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	dir := s.backupDirFor(dbName)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create backup dir: %w", err)
	}

	filename := fmt.Sprintf("%s-%s.sql.gz", dbName, time.Now().UTC().Format("20060102-150405"))
	finalPath := filepath.Join(dir, filename)
	tmpPath := finalPath + ".tmp"

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create backup file: %w", err)
	}
	cleanupTmp := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}

	gz := gzip.NewWriter(f)

	if s.devMode {
		_, _ = fmt.Fprintf(gz, "-- LaraPanel dev-mode PostgreSQL backup for %s at %s\nSELECT 1;\n", dbName, time.Now().UTC().Format(time.RFC3339))
	} else {
		cfg, err := pgx.ParseConfig(s.dsn)
		if err != nil {
			cleanupTmp()
			return nil, fmt.Errorf("parse postgres dsn: %w", err)
		}
		dumpCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()

		cmd := exec.CommandContext(dumpCtx, "pg_dump",
			"--no-owner",
			"--no-acl",
			"--clean",
			"--if-exists",
			"-h", cfg.Host,
			"-p", strconv.Itoa(int(cfg.Port)),
			"-U", cfg.User,
			dbName,
		)
		cmd.Env = append(os.Environ(), "PGPASSWORD="+cfg.Password)
		var stderr bytes.Buffer
		cmd.Stdout = gz
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			_ = gz.Close()
			cleanupTmp()
			return nil, fmt.Errorf("pg_dump failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
		}
	}

	if err := gz.Close(); err != nil {
		cleanupTmp()
		return nil, fmt.Errorf("finish gzip: %w", err)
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
	return &BackupInfo{
		Filename:  filename,
		SizeBytes: info.Size(),
		CreatedAt: info.ModTime().UTC(),
	}, nil
}

// BackupFilePath validates filename and returns the absolute path on disk.
func (s *PostgresService) BackupFilePath(dbID int64, filename string) (string, error) {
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
func (s *PostgresService) DeleteBackup(dbID int64, filename string) error {
	p, err := s.BackupFilePath(dbID, filename)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// RestoreBackup decompresses a .sql.gz backup and pipes it into psql for the target database.
func (s *PostgresService) RestoreBackup(ctx context.Context, dbID int64, filename string) error {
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
		return fmt.Errorf("open gzip backup: %w", err)
	}
	defer gz.Close()

	cfg, err := pgx.ParseConfig(s.dsn)
	if err != nil {
		return fmt.Errorf("parse postgres dsn: %w", err)
	}

	restoreCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(restoreCtx, "psql",
		"-v", "ON_ERROR_STOP=1",
		"-h", cfg.Host,
		"-p", strconv.Itoa(int(cfg.Port)),
		"-U", cfg.User,
		"-d", dbName,
	)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+cfg.Password)
	cmd.Stdin = gz
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(out.String())
		if len(msg) > 800 {
			msg = msg[len(msg)-800:]
		}
		return fmt.Errorf("psql restore failed: %w (%s)", err, msg)
	}
	return nil
}

// ListTables returns all user tables in the managed database with estimated row counts and sizes.
func (s *PostgresService) ListTables(ctx context.Context, dbID int64) ([]PGTableInfo, error) {
	dbName, err := s.lookupDBName(dbID)
	if err != nil {
		return nil, err
	}
	if s.devMode {
		return []PGTableInfo{
			{Schema: "public", Name: "users", EstRows: 12, TotalBytes: 32768},
			{Schema: "public", Name: "migrations", EstRows: 8, TotalBytes: 16384},
		}, nil
	}

	conn, err := s.connect(ctx, dbName)
	if err != nil {
		return nil, fmt.Errorf("connect database %s: %w", dbName, err)
	}
	defer conn.Close(ctx)

	qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	rows, err := conn.Query(qctx, `
		SELECT
			n.nspname AS schema_name,
			c.relname AS table_name,
			GREATEST(c.reltuples::bigint, 0) AS est_rows,
			pg_total_relation_size(c.oid)::bigint AS total_bytes
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p')
		  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
		ORDER BY n.nspname ASC, c.relname ASC
	`)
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

// BrowseTable returns column definitions and paginated rows for a specific table.
func (s *PostgresService) BrowseTable(ctx context.Context, dbID int64, schema, table string, limit, offset int) (*PGTableRows, error) {
	if !pgIdentViewerRegex.MatchString(schema) || !pgIdentViewerRegex.MatchString(table) {
		return nil, errors.New("invalid schema or table name")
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
			Schema: schema,
			Table:  table,
			Columns: []PGColumnInfo{
				{Name: "id", DataType: "bigint", IsNullable: false},
				{Name: "name", DataType: "varchar", IsNullable: false},
				{Name: "email", DataType: "varchar", IsNullable: false},
			},
			Rows: [][]any{
				{1, "Admin User", "admin@example.com"},
			},
			TotalRows:  1,
			Limit:      limit,
			Offset:     offset,
			DurationMS: 2,
		}, nil
	}

	conn, err := s.connect(ctx, dbName)
	if err != nil {
		return nil, fmt.Errorf("connect database %s: %w", dbName, err)
	}
	defer conn.Close(ctx)

	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	// Verify table exists in information_schema
	var exists int
	if err := conn.QueryRow(qctx,
		`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2`,
		schema, table,
	).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, fmt.Errorf("table %s.%s not found", schema, table)
	}

	// Column definitions
	colRows, err := conn.Query(qctx, `
		SELECT column_name, data_type, is_nullable, COALESCE(column_default, '')
		FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position ASC
	`, schema, table)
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

	ident := pgx.Identifier{schema, table}.Sanitize()

	var total int64
	if err := conn.QueryRow(qctx, fmt.Sprintf("SELECT COUNT(*)::bigint FROM %s", ident)).Scan(&total); err != nil {
		return nil, err
	}

	dataRows, err := conn.Query(qctx, fmt.Sprintf("SELECT * FROM %s LIMIT $1 OFFSET $2", ident), limit, offset)
	if err != nil {
		return nil, err
	}
	defer dataRows.Close()

	rowsOut := make([][]any, 0)
	for dataRows.Next() {
		vals, err := dataRows.Values()
		if err != nil {
			return nil, err
		}
		rowsOut = append(rowsOut, normalizePGValues(vals))
	}
	if err := dataRows.Err(); err != nil {
		return nil, err
	}

	return &PGTableRows{
		Schema:     schema,
		Table:      table,
		Columns:    cols,
		Rows:       rowsOut,
		TotalRows:  total,
		Limit:      limit,
		Offset:     offset,
		DurationMS: time.Since(start).Milliseconds(),
	}, nil
}

// RunQuery executes a SQL query against a managed PostgreSQL database with a 15s timeout and 200-row cap.
func (s *PostgresService) RunQuery(ctx context.Context, dbID int64, sqlText string, readOnly bool) (*PGQueryResult, error) {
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
			Rows:       [][]any{{"[dev-mode] query executed: " + sqlText}},
			RowCount:   1,
			CommandTag: "SELECT 1",
			DurationMS: 2,
		}, nil
	}

	conn, err := s.connect(ctx, dbName)
	if err != nil {
		return nil, fmt.Errorf("connect database %s: %w", dbName, err)
	}
	defer conn.Close(ctx)

	start := time.Now()
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	txOpts := pgx.TxOptions{}
	if readOnly {
		txOpts.AccessMode = pgx.ReadOnly
	}
	tx, err := conn.BeginTx(qctx, txOpts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(qctx) }()

	if _, err := tx.Exec(qctx, "SET LOCAL statement_timeout = '15s'"); err != nil {
		return nil, err
	}

	rows, err := tx.Query(qctx, sqlText)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	fds := rows.FieldDescriptions()
	colNames := make([]string, len(fds))
	for i, fd := range fds {
		colNames[i] = fd.Name
	}

	const maxRows = 200
	outRows := make([][]any, 0)
	truncated := false
	for rows.Next() {
		if len(outRows) >= maxRows {
			truncated = true
			break
		}
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		outRows = append(outRows, normalizePGValues(vals))
	}
	rows.Close()
	if err := rows.Err(); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	tag := rows.CommandTag().String()

	if !readOnly {
		if err := tx.Commit(qctx); err != nil {
			return nil, err
		}
	}

	return &PGQueryResult{
		Columns:    colNames,
		Rows:       outRows,
		RowCount:   len(outRows),
		Truncated:  truncated,
		CommandTag: tag,
		DurationMS: time.Since(start).Milliseconds(),
	}, nil
}

func normalizePGValues(vals []any) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		switch x := v.(type) {
		case nil:
			out[i] = nil
		case time.Time:
			out[i] = x.Format(time.RFC3339)
		case []byte:
			if len(x) <= 64 {
				out[i] = "\\x" + hex.EncodeToString(x)
			} else {
				out[i] = fmt.Sprintf("<%d bytes>", len(x))
			}
		case [16]byte:
			out[i] = fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", x[0:4], x[4:6], x[6:8], x[8:10], x[10:16])
		case map[string]any, []any:
			b, err := json.Marshal(x)
			if err == nil {
				out[i] = string(b)
			} else {
				out[i] = fmt.Sprint(x)
			}
		case string, bool, int, int16, int32, int64, float32, float64:
			out[i] = x
		default:
			out[i] = fmt.Sprint(x)
		}
	}
	return out
}
