package services

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"larapanel/internal/crypto"
	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

// EnvRevision represents a historical encrypted .env snapshot.
type EnvRevision struct {
	ID        int64     `json:"id"`
	SiteID    int64     `json:"site_id"`
	Version   int       `json:"version"`
	CreatedBy *int64    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// EnvState holds the decrypted .env text and metadata.
type EnvState struct {
	SiteID    int64     `json:"site_id"`
	Content   string    `json:"content"`
	Version   int       `json:"version"`
	InSync    bool      `json:"in_sync"`
	UpdatedAt time.Time `json:"updated_at"`
}

// EnvService manages encrypted .env state in SQLite + atomic sync to shared/.env.
type EnvService struct {
	db      *sql.DB
	cipher  *crypto.Cipher
	sysUser *sysuser.Manager
}

// NewEnvService constructs an EnvService.
func NewEnvService(db *sql.DB, cipher *crypto.Cipher, sysUser *sysuser.Manager) *EnvService {
	return &EnvService{db: db, cipher: cipher, sysUser: sysUser}
}

// DefaultLaravelEnv generates a starter .env template for a newly provisioned Laravel site.
func DefaultLaravelEnv(siteName, domain string, forceHTTPS bool, redisDB int, redisPassword string) (string, error) {
	keyBytes, err := crypto.RandomHex(24)
	if err != nil {
		return "", err
	}
	scheme := "https"
	if !forceHTTPS {
		scheme = "http"
	}
	appKey := "base64:" + encodeBase64Pad(keyBytes[:32])
	lines := []string{
		fmt.Sprintf("APP_NAME=%q", siteName),
		"APP_ENV=production",
		"APP_KEY=" + appKey,
		"APP_DEBUG=false",
		fmt.Sprintf("APP_URL=%s://%s", scheme, domain),
		"",
		"LOG_CHANNEL=stack",
		"LOG_LEVEL=warning",
		"",
		"DB_CONNECTION=pgsql",
		"DB_HOST=127.0.0.1",
		"DB_PORT=5432",
		"DB_DATABASE=laravel",
		"DB_USERNAME=laravel",
		"DB_PASSWORD=",
		"",
		"SESSION_DRIVER=redis",
		"CACHE_STORE=redis",
		"QUEUE_CONNECTION=redis",
		"",
		"REDIS_CLIENT=phpredis",
		"REDIS_HOST=127.0.0.1",
		"REDIS_PASSWORD=" + formatEnvValue(redisPassword),
		"REDIS_PORT=6379",
		fmt.Sprintf("REDIS_DB=%d", redisDB),
		fmt.Sprintf("REDIS_CACHE_DB=%d", redisDB),
		"",
	}
	return strings.Join(lines, "\n"), nil
}

func encodeBase64Pad(raw string) string {
	// 32 ASCII hex bytes make a valid 32-byte Laravel APP_KEY.
	const tbl = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	src := []byte(raw)
	var out strings.Builder
	for i := 0; i < len(src); i += 3 {
		var b0, b1, b2 byte
		b0 = src[i]
		if i+1 < len(src) {
			b1 = src[i+1]
		}
		if i+2 < len(src) {
			b2 = src[i+2]
		}
		out.WriteByte(tbl[b0>>2])
		out.WriteByte(tbl[((b0&0x03)<<4)|(b1>>4)])
		if i+1 < len(src) {
			out.WriteByte(tbl[((b1&0x0f)<<2)|(b2>>6)])
		} else {
			out.WriteByte('=')
		}
		if i+2 < len(src) {
			out.WriteByte(tbl[b2&0x3f])
		} else {
			out.WriteByte('=')
		}
	}
	return out.String()
}

// Get returns the decrypted .env content and whether shared/.env on disk matches SQLite.
func (s *EnvService) Get(siteID int64, slug string) (*EnvState, error) {
	var enc, sha string
	var version int
	var updatedAt time.Time
	err := s.db.QueryRow(`SELECT content_enc, sha256_hash, version, updated_at FROM site_envs WHERE site_id = ?`, siteID).
		Scan(&enc, &sha, &version, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		diskPath := filepath.Join(s.sysUser.SiteRoot(slug), "shared", ".env")
		if raw, rerr := os.ReadFile(diskPath); rerr == nil {
			return &EnvState{
				SiteID:    siteID,
				Content:   string(raw),
				Version:   0,
				InSync:    true,
				UpdatedAt: time.Now().UTC(),
			}, nil
		}
		return &EnvState{SiteID: siteID, Content: "", Version: 0, InSync: true, UpdatedAt: time.Now().UTC()}, nil
	}
	if err != nil {
		return nil, err
	}
	plain, err := s.cipher.Decrypt(enc)
	if err != nil {
		return nil, fmt.Errorf("decrypt .env: %w", err)
	}

	inSync := false
	diskPath := filepath.Join(s.sysUser.SiteRoot(slug), "shared", ".env")
	if diskRaw, rerr := os.ReadFile(diskPath); rerr == nil {
		inSync = crypto.SHA256Hex(string(diskRaw)) == sha
	}

	return &EnvState{
		SiteID:    siteID,
		Content:   plain,
		Version:   version,
		InSync:    inSync,
		UpdatedAt: updatedAt,
	}, nil
}

// Save encrypts content into SQLite, records a revision, and writes shared/.env atomically.
func (s *EnvService) Save(siteID int64, slug, content string, userID *int64) (*EnvState, error) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if normalized != "" && !strings.HasSuffix(normalized, "\n") {
		normalized += "\n"
	}

	enc, err := s.cipher.Encrypt(normalized)
	if err != nil {
		return nil, err
	}
	sha := crypto.SHA256Hex(normalized)

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var version int
	err = tx.QueryRow(`SELECT version FROM site_envs WHERE site_id = ?`, siteID).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		version = 1
		_, err = tx.Exec(
			`INSERT INTO site_envs (site_id, content_enc, sha256_hash, version) VALUES (?, ?, ?, ?)`,
			siteID, enc, sha, version,
		)
	} else if err == nil {
		version++
		_, err = tx.Exec(
			`UPDATE site_envs SET content_enc = ?, sha256_hash = ?, version = ?, updated_at = CURRENT_TIMESTAMP WHERE site_id = ?`,
			enc, sha, version, siteID,
		)
	}
	if err != nil {
		return nil, err
	}

	var uidArg any
	if userID != nil {
		uidArg = *userID
	}
	if _, err := tx.Exec(
		`INSERT INTO site_env_revisions (site_id, version, content_enc, created_by) VALUES (?, ?, ?, ?)`,
		siteID, version, enc, uidArg,
	); err != nil {
		return nil, err
	}
	// Keep latest 25 revisions per site.
	_, _ = tx.Exec(`
		DELETE FROM site_env_revisions
		WHERE site_id = ? AND id NOT IN (
			SELECT id FROM site_env_revisions WHERE site_id = ? ORDER BY version DESC LIMIT 25
		)
	`, siteID, siteID)

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if err := s.writeToDisk(slug, normalized); err != nil {
		return nil, err
	}

	return s.Get(siteID, slug)
}

func (s *EnvService) writeToDisk(slug, content string) error {
	envPath := filepath.Join(s.sysUser.SiteRoot(slug), "shared", ".env")
	if err := model.AtomicWriteFile(envPath, []byte(content), 0o600); err != nil {
		return fmt.Errorf("write shared/.env: %w", err)
	}
	return s.sysUser.ChownSite(envPath, sysuser.Username(slug))
}

// ListRevisions returns recent .env revision metadata for a site.
func (s *EnvService) ListRevisions(siteID int64) ([]EnvRevision, error) {
	rows, err := s.db.Query(`
		SELECT id, site_id, version, created_by, created_at
		FROM site_env_revisions
		WHERE site_id = ?
		ORDER BY version DESC
		LIMIT 25
	`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]EnvRevision, 0)
	for rows.Next() {
		var r EnvRevision
		var cb sql.NullInt64
		if err := rows.Scan(&r.ID, &r.SiteID, &r.Version, &cb, &r.CreatedAt); err != nil {
			return nil, err
		}
		if cb.Valid {
			v := cb.Int64
			r.CreatedBy = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RestoreRevision restores an older encrypted .env revision as the active version.
func (s *EnvService) RestoreRevision(siteID int64, slug string, revID int64, userID *int64) (*EnvState, error) {
	var enc string
	err := s.db.QueryRow(`SELECT content_enc FROM site_env_revisions WHERE id = ? AND site_id = ?`, revID, siteID).Scan(&enc)
	if err != nil {
		return nil, err
	}
	plain, err := s.cipher.Decrypt(enc)
	if err != nil {
		return nil, err
	}
	return s.Save(siteID, slug, plain, userID)
}

// InjectKeys merges key=value pairs into a site's encrypted .env and syncs to disk.
func (s *EnvService) InjectKeys(siteID int64, slug string, updates map[string]string, userID *int64) (*EnvState, error) {
	cur, err := s.Get(siteID, slug)
	if err != nil {
		return nil, err
	}
	merged := UpsertKeys(cur.Content, updates)
	return s.Save(siteID, slug, merged, userID)
}

// UpsertKeys updates or appends KEY=VALUE lines while preserving comments, blank lines, and existing order.
func UpsertKeys(content string, updates map[string]string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}

	seen := make(map[string]bool, len(updates))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		key = strings.TrimPrefix(key, "export ")
		if val, ok := updates[key]; ok {
			lines[i] = key + "=" + formatEnvValue(val)
			seen[key] = true
		}
	}

	missing := make([]string, 0)
	for k := range updates {
		if !seen[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	for _, k := range missing {
		lines = append(lines, k+"="+formatEnvValue(updates[k]))
	}

	out := strings.Join(lines, "\n")
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

// ParseEnvKeys extracts KEY=VALUE pairs from a .env string, stripping optional surrounding quotes.
func ParseEnvKeys(content string) map[string]string {
	out := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(strings.TrimPrefix(trimmed[:eq], "export "))
		val := strings.TrimSpace(trimmed[eq+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				unq := val[1 : len(val)-1]
				if val[0] == '"' {
					unq = strings.ReplaceAll(unq, `\"`, `"`)
					unq = strings.ReplaceAll(unq, `\\`, `\`)
				}
				val = unq
			}
		}
		out[key] = val
	}
	return out
}

// MaskSecret returns a short non-reversible preview of a secret token (e.g. "nw_l••••9a1f").
func MaskSecret(val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	if len(val) <= 8 {
		return "••••••••"
	}
	return val[:4] + "••••" + val[len(val)-4:]
}

func formatEnvValue(val string) string {
	if val == "" {
		return ""
	}
	if strings.ContainsAny(val, " \t#\"'$\\") {
		escaped := strings.ReplaceAll(val, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return val
}
