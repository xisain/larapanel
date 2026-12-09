package services

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

const DefaultNightwatchPort = 2407

const workerTemplateStr = `[program:larapanel-{{ .SiteSlug }}-{{ .Name }}]
process_name=%(program_name)s_%(process_num)02d
command=/usr/bin/php{{ .PHPVersion }} {{ .SitesDir }}/{{ .SiteSlug }}/current/artisan queue:work {{ .Connection }} --queue={{ .Queue }} --sleep={{ .Sleep }} --tries={{ .Tries }} --max-time={{ .MaxTime }} --timeout={{ .Timeout }} --memory={{ .MemoryLimitMB }}
autostart={{ if .AutoStart }}true{{ else }}false{{ end }}
autorestart=true
stopasgroup=true
killasgroup=true
user=lp-{{ .SiteSlug }}
numprocs={{ .NumProcs }}
redirect_stderr=true
stdout_logfile={{ .SitesDir }}/{{ .SiteSlug }}/shared/storage/logs/worker-{{ .Name }}.log
stdout_logfile_maxbytes=10MB
stdout_logfile_backups=3
stopwaitsecs={{ .StopWaitSecs }}
`

const nightwatchTemplateStr = `[program:larapanel-nightwatch-{{ .SiteSlug }}]
process_name=%(program_name)s
directory={{ .SitesDir }}/{{ .SiteSlug }}/current
command=/usr/bin/php{{ .PHPVersion }} {{ .SitesDir }}/{{ .SiteSlug }}/current/artisan nightwatch:agent
environment=NIGHTWATCH_INGEST_URI="127.0.0.1:{{ .Port }}"
autostart=true
autorestart=true
stopasgroup=true
killasgroup=true
user=lp-{{ .SiteSlug }}
numprocs=1
redirect_stderr=true
stdout_logfile={{ .SitesDir }}/{{ .SiteSlug }}/shared/storage/logs/nightwatch.log
stdout_logfile_maxbytes=10MB
stdout_logfile_backups=2
stopwaitsecs=15
`

var (
	workerTmpl     = template.Must(template.New("supervisor_worker").Parse(workerTemplateStr))
	nightwatchTmpl = template.Must(template.New("supervisor_nightwatch").Parse(nightwatchTemplateStr))
)

// SupervisorService manages Laravel queue:work processes under Supervisor.
type SupervisorService struct {
	db      *sql.DB
	confDir string
	sysUser *sysuser.Manager
	sites   string
	devMode bool
}

// NewSupervisorService constructs a SupervisorService.
func NewSupervisorService(db *sql.DB, confDir string, sysUser *sysuser.Manager, sitesDir string, devMode bool) *SupervisorService {
	return &SupervisorService{
		db:      db,
		confDir: confDir,
		sysUser: sysUser,
		sites:   strings.TrimRight(sitesDir, "/"),
		devMode: devMode,
	}
}

// RenderConfig renders the Supervisor INI program block for a queue worker.
func (s *SupervisorService) RenderConfig(siteSlug, phpVersion string, w model.QueueWorker) (string, error) {
	if err := model.ValidateSlug(siteSlug); err != nil {
		return "", err
	}
	if !model.WorkerNameRegex.MatchString(w.Name) {
		return "", fmt.Errorf("invalid worker name %q", w.Name)
	}
	ver := model.NormalizePHPVersion(phpVersion)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	err := workerTmpl.Execute(&buf, map[string]any{
		"SiteSlug":      siteSlug,
		"PHPVersion":    ver,
		"SitesDir":      s.sites,
		"Name":          w.Name,
		"Connection":    safeArg(w.Connection, "redis"),
		"Queue":         safeArg(w.Queue, "default"),
		"Sleep":         clampInt(w.Sleep, 1, 60, 3),
		"Tries":         clampInt(w.Tries, 1, 100, 3),
		"MaxTime":       clampInt(w.MaxTime, 60, 86400, 3600),
		"Timeout":       clampInt(w.Timeout, 10, 3600, 90),
		"MemoryLimitMB": clampInt(w.MemoryLimitMB, 32, 1024, 128),
		"AutoStart":     w.AutoStart,
		"NumProcs":      clampInt(w.NumProcs, 1, 8, 1),
		"StopWaitSecs":  clampInt(w.StopWaitSecs, 5, 600, 60),
	})
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

func safeArg(v, fallback string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, " \t\r\n;|&$`'\"") {
		return fallback
	}
	return v
}

func clampInt(v, minV, maxV, fallback int) int {
	if v == 0 {
		return fallback
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func (s *SupervisorService) confPath(siteSlug, workerName string) string {
	return filepath.Join(s.confDir, fmt.Sprintf("larapanel-%s-%s.conf", siteSlug, workerName))
}

func programGroup(siteSlug, workerName string) string {
	return fmt.Sprintf("larapanel-%s-%s:*", siteSlug, workerName)
}

// ListBySite returns configured workers for a site enriched with live supervisorctl status.
func (s *SupervisorService) ListBySite(ctx context.Context, siteID int64, siteSlug string) ([]model.QueueWorker, error) {
	rows, err := s.db.Query(`
		SELECT id, site_id, name, connection, queue, numprocs, tries, timeout, sleep, max_time, memory_limit_mb, stopwaitsecs, auto_start, created_at, updated_at
		FROM queue_workers
		WHERE site_id = ?
		ORDER BY name ASC
	`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	statuses := s.fetchRuntimeStatuses(ctx, siteSlug)
	out := make([]model.QueueWorker, 0)
	for rows.Next() {
		var w model.QueueWorker
		var auto int
		if err := rows.Scan(&w.ID, &w.SiteID, &w.Name, &w.Connection, &w.Queue, &w.NumProcs, &w.Tries, &w.Timeout, &w.Sleep, &w.MaxTime, &w.MemoryLimitMB, &w.StopWaitSecs, &auto, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, err
		}
		w.AutoStart = auto == 1
		if st, ok := statuses[w.Name]; ok {
			w.RuntimeStatus = st
		} else if s.devMode {
			w.RuntimeStatus = "DEV_MODE"
		} else {
			w.RuntimeStatus = "UNKNOWN"
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *SupervisorService) fetchRuntimeStatuses(ctx context.Context, siteSlug string) map[string]string {
	out := make(map[string]string)
	if s.devMode {
		return out
	}
	raw, err := exec.CommandContext(ctx, "supervisorctl", "status").CombinedOutput()
	if err != nil && len(raw) == 0 {
		return out
	}
	prefix := "larapanel-" + siteSlug + "-"
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		procName := fields[0]
		state := fields[1]
		if !strings.HasPrefix(procName, prefix) {
			continue
		}
		rest := strings.TrimPrefix(procName, prefix)
		// Strip ":larapanel-<slug>-<name>_00"
		if idx := strings.IndexByte(rest, ':'); idx >= 0 {
			rest = rest[:idx]
		}
		out[rest] = state
	}
	return out
}

// Save creates or updates a queue worker, writes its Supervisor conf, and updates supervisorctl.
func (s *SupervisorService) Save(ctx context.Context, siteSlug, phpVersion string, w model.QueueWorker) (*model.QueueWorker, error) {
	if err := model.ValidateSlug(siteSlug); err != nil {
		return nil, err
	}
	if !model.WorkerNameRegex.MatchString(w.Name) {
		return nil, fmt.Errorf("invalid worker name %q", w.Name)
	}
	w.Connection = safeArg(w.Connection, "redis")
	w.Queue = safeArg(w.Queue, "default")
	w.NumProcs = clampInt(w.NumProcs, 1, 8, 1)
	w.Tries = clampInt(w.Tries, 1, 100, 3)
	w.Timeout = clampInt(w.Timeout, 10, 3600, 90)
	w.Sleep = clampInt(w.Sleep, 1, 60, 3)
	w.MaxTime = clampInt(w.MaxTime, 60, 86400, 3600)
	w.MemoryLimitMB = clampInt(w.MemoryLimitMB, 32, 1024, 128)
	w.StopWaitSecs = clampInt(w.StopWaitSecs, 5, 600, 60)

	rendered, err := s.RenderConfig(siteSlug, phpVersion, w)
	if err != nil {
		return nil, err
	}

	autoInt := 0
	if w.AutoStart {
		autoInt = 1
	}

	if w.ID > 0 {
		_, err = s.db.Exec(`
			UPDATE queue_workers
			SET connection=?, queue=?, numprocs=?, tries=?, timeout=?, sleep=?, max_time=?, memory_limit_mb=?, stopwaitsecs=?, auto_start=?, updated_at=CURRENT_TIMESTAMP
			WHERE id=? AND site_id=?
		`, w.Connection, w.Queue, w.NumProcs, w.Tries, w.Timeout, w.Sleep, w.MaxTime, w.MemoryLimitMB, w.StopWaitSecs, autoInt, w.ID, w.SiteID)
	} else {
		var res sql.Result
		res, err = s.db.Exec(`
			INSERT INTO queue_workers (site_id, name, connection, queue, numprocs, tries, timeout, sleep, max_time, memory_limit_mb, stopwaitsecs, auto_start)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, w.SiteID, w.Name, w.Connection, w.Queue, w.NumProcs, w.Tries, w.Timeout, w.Sleep, w.MaxTime, w.MemoryLimitMB, w.StopWaitSecs, autoInt)
		if err == nil {
			w.ID, _ = res.LastInsertId()
		}
	}
	if err != nil {
		return nil, err
	}

	if err := model.AtomicWriteFile(s.confPath(siteSlug, w.Name), []byte(rendered), 0o644); err != nil {
		return nil, fmt.Errorf("write supervisor conf: %w", err)
	}
	if err := s.reloadSupervisor(ctx); err != nil {
		return nil, err
	}
	return &w, nil
}

// Control runs start, stop, or restart on a worker group.
func (s *SupervisorService) Control(ctx context.Context, siteID int64, siteSlug string, workerID int64, action string) error {
	var name string
	if err := s.db.QueryRow(`SELECT name FROM queue_workers WHERE id=? AND site_id=?`, workerID, siteID).Scan(&name); err != nil {
		return err
	}
	switch action {
	case "start", "stop", "restart":
	default:
		return fmt.Errorf("invalid worker action %q", action)
	}
	if s.devMode {
		return nil
	}
	cmd := exec.CommandContext(ctx, "supervisorctl", action, programGroup(siteSlug, name))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("supervisorctl %s: %w (%s)", action, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Delete removes a queue worker from Supervisor and SQLite.
func (s *SupervisorService) Delete(ctx context.Context, siteID int64, siteSlug string, workerID int64) error {
	var name string
	if err := s.db.QueryRow(`SELECT name FROM queue_workers WHERE id=? AND site_id=?`, workerID, siteID).Scan(&name); err != nil {
		return err
	}
	if !s.devMode {
		_ = exec.CommandContext(ctx, "supervisorctl", "stop", programGroup(siteSlug, name)).Run()
	}
	_ = os.Remove(s.confPath(siteSlug, name))
	if !s.devMode {
		_ = s.reloadSupervisor(ctx)
	}
	_, err := s.db.Exec(`DELETE FROM queue_workers WHERE id=? AND site_id=?`, workerID, siteID)
	return err
}

// ResyncForSite re-renders all Supervisor worker configs for a site (e.g. after switching PHP version).
func (s *SupervisorService) ResyncForSite(ctx context.Context, siteID int64, siteSlug, phpVersion string) error {
	workers, err := s.ListBySite(ctx, siteID, siteSlug)
	if err != nil {
		return err
	}
	if len(workers) == 0 {
		return nil
	}
	for _, w := range workers {
		rendered, err := s.RenderConfig(siteSlug, phpVersion, w)
		if err != nil {
			return err
		}
		if err := model.AtomicWriteFile(s.confPath(siteSlug, w.Name), []byte(rendered), 0o644); err != nil {
			return err
		}
	}
	return s.reloadSupervisor(ctx)
}

// DeleteAllForSite removes all Supervisor worker configs for a site being deleted.
func (s *SupervisorService) DeleteAllForSite(ctx context.Context, siteID int64, siteSlug string) error {
	rows, err := s.db.Query(`SELECT id FROM queue_workers WHERE site_id=?`, siteID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		_ = s.Delete(ctx, siteID, siteSlug, id)
	}
	return nil
}

// TailLog returns the last maxLines lines of worker-<name>.log.
func (s *SupervisorService) TailLog(siteSlug, workerName string, maxLines int) (string, error) {
	if !model.WorkerNameRegex.MatchString(workerName) {
		return "", fmt.Errorf("invalid worker name %q", workerName)
	}
	logPath := filepath.Join(s.sysUser.SiteRoot(siteSlug), "shared", "storage", "logs", fmt.Sprintf("worker-%s.log", workerName))
	return tailFile(logPath, maxLines)
}

func (s *SupervisorService) nightwatchConfPath(siteSlug string) string {
	return filepath.Join(s.confDir, fmt.Sprintf("larapanel-nightwatch-%s.conf", siteSlug))
}

func nightwatchProgramName(siteSlug string) string {
	return fmt.Sprintf("larapanel-nightwatch-%s", siteSlug)
}

// RenderNightwatchConfig renders the Supervisor INI program block for a site's Laravel Nightwatch agent.
func (s *SupervisorService) RenderNightwatchConfig(siteSlug, phpVersion string, port int) (string, error) {
	if err := model.ValidateSlug(siteSlug); err != nil {
		return "", err
	}
	ver := model.NormalizePHPVersion(phpVersion)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return "", err
	}
	if port < 1024 || port > 65535 {
		port = 2407
	}
	var buf bytes.Buffer
	err := nightwatchTmpl.Execute(&buf, map[string]any{
		"SiteSlug":   siteSlug,
		"PHPVersion": ver,
		"SitesDir":   s.sites,
		"Port":       port,
	})
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

// ConfigureNightwatch enables/updates or disables the Supervisor program for a site's Nightwatch agent.
func (s *SupervisorService) ConfigureNightwatch(ctx context.Context, siteSlug, phpVersion string, enabled bool, port int) error {
	if err := model.ValidateSlug(siteSlug); err != nil {
		return err
	}
	confPath := s.nightwatchConfPath(siteSlug)
	if !enabled {
		if !s.devMode {
			_ = exec.CommandContext(ctx, "supervisorctl", "stop", nightwatchProgramName(siteSlug)).Run()
		}
		_ = os.Remove(confPath)
		return s.reloadSupervisor(ctx)
	}

	rendered, err := s.RenderNightwatchConfig(siteSlug, phpVersion, port)
	if err != nil {
		return err
	}
	if err := model.AtomicWriteFile(confPath, []byte(rendered), 0o644); err != nil {
		return fmt.Errorf("write nightwatch supervisor conf: %w", err)
	}
	return s.reloadSupervisor(ctx)
}

// ControlNightwatch runs start, stop, or restart on a site's Nightwatch Supervisor program.
func (s *SupervisorService) ControlNightwatch(ctx context.Context, siteSlug, action string) error {
	if err := model.ValidateSlug(siteSlug); err != nil {
		return err
	}
	switch action {
	case "start", "stop", "restart":
	default:
		return fmt.Errorf("invalid nightwatch action %q", action)
	}
	if s.devMode {
		return nil
	}
	cmd := exec.CommandContext(ctx, "supervisorctl", action, nightwatchProgramName(siteSlug))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("supervisorctl %s nightwatch: %w (%s)", action, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// NightwatchStatus returns the live Supervisor status for a site's Nightwatch agent.
func (s *SupervisorService) NightwatchStatus(ctx context.Context, siteSlug string, enabled bool) string {
	if !enabled {
		return "DISABLED"
	}
	if s.devMode {
		return "DEV_MODE"
	}
	raw, err := exec.CommandContext(ctx, "supervisorctl", "status", nightwatchProgramName(siteSlug)).CombinedOutput()
	if err != nil && len(raw) == 0 {
		return "UNKNOWN"
	}
	fields := strings.Fields(string(raw))
	if len(fields) >= 2 {
		return fields[1]
	}
	return "UNKNOWN"
}

// TailNightwatchLog returns the last maxLines lines of shared/storage/logs/nightwatch.log.
func (s *SupervisorService) TailNightwatchLog(siteSlug string, maxLines int) (string, error) {
	if err := model.ValidateSlug(siteSlug); err != nil {
		return "", err
	}
	p := filepath.Join(s.sysUser.SiteRoot(siteSlug), "shared", "storage", "logs", "nightwatch.log")
	return tailFile(p, maxLines)
}

func (s *SupervisorService) reloadSupervisor(ctx context.Context) error {
	if s.devMode {
		return nil
	}
	if out, err := exec.CommandContext(ctx, "supervisorctl", "reread").CombinedOutput(); err != nil {
		return fmt.Errorf("supervisorctl reread: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(ctx, "supervisorctl", "update").CombinedOutput(); err != nil {
		return fmt.Errorf("supervisorctl update: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func tailFile(path string, maxLines int) (string, error) {
	if maxLines <= 0 {
		maxLines = 200
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n"), nil
}
