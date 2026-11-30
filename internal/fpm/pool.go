package fpm

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"larapanel/internal/model"
)

const poolTemplateStr = `[larapanel-{{ .PHPVersion }}-{{ .Slug }}]
user = lp-{{ .Slug }}
group = lp-{{ .Slug }}

listen = {{ .SocketPath }}
listen.owner = caddy
listen.group = caddy
listen.mode = 0660

pm = ondemand
pm.max_children = {{ .FPMMaxChildren }}
pm.process_idle_timeout = 30s
pm.max_requests = 500

request_terminate_timeout = 60s
catch_workers_output = yes
decorate_workers_output = no
clear_env = yes

php_admin_value[memory_limit] = {{ .FPMMemoryLimitMB }}M
php_admin_value[upload_max_filesize] = 64M
php_admin_value[post_max_size] = 64M
php_admin_value[max_execution_time] = 60
php_admin_value[open_basedir] = {{ .SitesDir }}/{{ .Slug }}:/tmp:/usr/share/php
php_admin_value[error_log] = {{ .SitesDir }}/{{ .Slug }}/shared/storage/logs/php-fpm.log
php_admin_flag[log_errors] = on
php_admin_flag[display_errors] = off
php_admin_value[disable_functions] = exec,passthru,shell_exec,system,proc_open,popen,pcntl_exec
`

var poolTmpl = template.Must(template.New("fpm_pool").Parse(poolTemplateStr))

// Manager manages per-site multi-PHP (8.3–8.5) FPM ondemand pool configurations.
type Manager struct {
	phpBaseDir    string
	legacyPoolDir string
	sitesDir      string
	devMode       bool
}

// NewManager creates a multi-version PHP-FPM pool manager.
// When legacyPoolDir is non-empty (e.g. dev/test override), pools are written to <legacyPoolDir>/<ver>/larapanel-<slug>.conf.
func NewManager(phpBaseDir, legacyPoolDir, sitesDir string, devMode bool) *Manager {
	if strings.TrimSpace(phpBaseDir) == "" {
		phpBaseDir = "/etc/php"
	}
	return &Manager{
		phpBaseDir:    strings.TrimRight(phpBaseDir, "/"),
		legacyPoolDir: strings.TrimRight(strings.TrimSpace(legacyPoolDir), "/"),
		sitesDir:      strings.TrimRight(sitesDir, "/"),
		devMode:       devMode,
	}
}

// RenderPool returns the rendered PHP-FPM pool configuration file contents for a site.
func (m *Manager) RenderPool(site model.Site) (string, error) {
	if err := model.ValidateSlug(site.Slug); err != nil {
		return "", err
	}
	ver := model.NormalizePHPVersion(site.PHPVersion)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return "", err
	}
	maxChildren := site.FPMMaxChildren
	if maxChildren < 1 {
		maxChildren = 6
	}
	memLimit := site.FPMMemoryLimitMB
	if memLimit < 32 {
		memLimit = 128
	}
	var buf bytes.Buffer
	err := poolTmpl.Execute(&buf, map[string]any{
		"Slug":             site.Slug,
		"PHPVersion":       ver,
		"SocketPath":       model.FPMSocketPath(ver, site.Slug),
		"FPMMaxChildren":   maxChildren,
		"FPMMemoryLimitMB": memLimit,
		"SitesDir":         m.sitesDir,
	})
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

// PoolPath returns the conf path for the given PHP version and site slug.
func (m *Manager) PoolPath(phpVersion, slug string) string {
	ver := model.NormalizePHPVersion(phpVersion)
	if m.legacyPoolDir != "" {
		return filepath.Join(m.legacyPoolDir, ver, fmt.Sprintf("larapanel-%s.conf", slug))
	}
	return filepath.Join(m.phpBaseDir, ver, "fpm", "pool.d", fmt.Sprintf("larapanel-%s.conf", slug))
}

// WritePool writes the site's PHP-FPM pool configuration atomically.
func (m *Manager) WritePool(site model.Site) error {
	content, err := m.RenderPool(site)
	if err != nil {
		return err
	}
	return model.AtomicWriteFile(m.PoolPath(site.PHPVersion, site.Slug), []byte(content), 0o644)
}

// DeletePool removes the site's PHP-FPM pool configuration for phpVersion if it exists.
func (m *Manager) DeletePool(phpVersion, slug string) error {
	if err := model.ValidateSlug(slug); err != nil {
		return err
	}
	ver := model.NormalizePHPVersion(phpVersion)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return err
	}
	err := os.Remove(m.PoolPath(ver, slug))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Reload gracefully reloads php<version>-fpm so new pools or OPcache realpath updates take effect.
func (m *Manager) Reload(ctx context.Context, phpVersion string) error {
	ver := model.NormalizePHPVersion(phpVersion)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return err
	}
	if m.devMode {
		return nil
	}
	unit := fmt.Sprintf("php%s-fpm", ver)
	cmd := exec.CommandContext(ctx, "systemctl", "reload", unit)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("reload %s: %w (%s)", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SwitchVersion safely transitions a site's PHP-FPM pool and Caddy upstream without dropping traffic.
func (m *Manager) SwitchVersion(ctx context.Context, oldVersion string, updated model.Site, syncCaddy func(context.Context) error) error {
	oldVer := model.NormalizePHPVersion(oldVersion)
	newVer := model.NormalizePHPVersion(updated.PHPVersion)

	if err := m.WritePool(updated); err != nil {
		return fmt.Errorf("write php%s-fpm pool: %w", newVer, err)
	}
	if err := m.Reload(ctx, newVer); err != nil {
		return err
	}
	if syncCaddy != nil {
		if err := syncCaddy(ctx); err != nil {
			return fmt.Errorf("sync caddy: %w", err)
		}
	}
	if oldVer != newVer {
		_ = m.DeletePool(oldVer, updated.Slug)
		_ = m.Reload(ctx, oldVer)
	}
	return nil
}
