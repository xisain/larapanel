package services

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"strings"
	"text/template"

	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

const cronTemplateStr = `# Managed automatically by LaraPanel - do not edit manually
SHELL=/bin/bash
PATH=/usr/local/sbin:/usr/local/bin:/sbin:/bin:/usr/sbin:/usr/bin
{{- range .Entries }}
* * * * * lp-{{ .Slug }} cd {{ $.SitesDir }}/{{ .Slug }}/current && /usr/bin/php{{ .PHPVersion }} artisan schedule:run >> {{ $.SitesDir }}/{{ .Slug }}/shared/storage/logs/scheduler.log 2>&1
{{- end }}
`

var cronTmpl = template.Must(template.New("larapanel_cron").Parse(cronTemplateStr))

// CronEntry describes a site with Laravel cron scheduling enabled.
type CronEntry struct {
	Slug       string
	PHPVersion string
}

// CronService manages /etc/cron.d/larapanel-scheduler for sites with scheduler enabled.
type CronService struct {
	db       *sql.DB
	cronPath string
	sitesDir string
	sysUser  *sysuser.Manager
}

// NewCronService constructs a CronService.
func NewCronService(db *sql.DB, cronPath, sitesDir string, sysUser *sysuser.Manager) *CronService {
	return &CronService{
		db:       db,
		cronPath: cronPath,
		sitesDir: strings.TrimRight(sitesDir, "/"),
		sysUser:  sysUser,
	}
}

// Render builds the /etc/cron.d/larapanel-scheduler contents for the provided site entries.
func (s *CronService) Render(entries []CronEntry) (string, error) {
	normalized := make([]CronEntry, 0, len(entries))
	for _, e := range entries {
		if err := model.ValidateSlug(e.Slug); err != nil {
			return "", err
		}
		ver := model.NormalizePHPVersion(e.PHPVersion)
		if err := model.ValidatePHPVersion(ver); err != nil {
			return "", err
		}
		normalized = append(normalized, CronEntry{Slug: e.Slug, PHPVersion: ver})
	}
	var buf bytes.Buffer
	err := cronTmpl.Execute(&buf, map[string]any{
		"Entries":  normalized,
		"SitesDir": s.sitesDir,
	})
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

// Sync queries all sites with scheduler_enabled = 1 and atomically updates the cron file.
func (s *CronService) Sync() error {
	rows, err := s.db.Query(`SELECT slug, php_version FROM sites WHERE scheduler_enabled = 1 ORDER BY slug ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()

	var entries []CronEntry
	for rows.Next() {
		var e CronEntry
		if err := rows.Scan(&e.Slug, &e.PHPVersion); err != nil {
			return err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	rendered, err := s.Render(entries)
	if err != nil {
		return err
	}
	return model.AtomicWriteFile(s.cronPath, []byte(rendered), 0o644)
}

// SetEnabled toggles scheduler_enabled for a site and syncs the cron file.
func (s *CronService) SetEnabled(siteID int64, enabled bool) error {
	val := 0
	if enabled {
		val = 1
	}
	if _, err := s.db.Exec(`UPDATE sites SET scheduler_enabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, val, siteID); err != nil {
		return err
	}
	return s.Sync()
}

// TailLog returns recent lines of shared/storage/logs/scheduler.log.
func (s *CronService) TailLog(slug string, maxLines int) (string, error) {
	if err := model.ValidateSlug(slug); err != nil {
		return "", err
	}
	p := filepath.Join(s.sysUser.SiteRoot(slug), "shared", "storage", "logs", "scheduler.log")
	return tailFile(p, maxLines)
}
