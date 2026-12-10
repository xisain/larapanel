package model

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	SlugRegex            = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,30}$`)
	DomainRegex          = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	IdentifierRegex      = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)
	WorkerNameRegex      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	SupportedPHPVersions = []string{"8.3", "8.4", "8.5"}
)

// NormalizePHPVersion returns a valid default PHP version ("8.3") when empty.
func NormalizePHPVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "8.3"
	}
	return v
}

// ValidatePHPVersion ensures version is one of the supported PHP runtimes (8.3–8.5).
func ValidatePHPVersion(v string) error {
	v = NormalizePHPVersion(v)
	for _, s := range SupportedPHPVersions {
		if v == s {
			return nil
		}
	}
	return fmt.Errorf("unsupported php_version %q: must be 8.3, 8.4, or 8.5", v)
}

// PHPBinary returns the CLI binary path for a given PHP version.
func PHPBinary(v string) string {
	return "/usr/bin/php" + NormalizePHPVersion(v)
}

// FPMSocketPath returns the versioned PHP-FPM Unix socket path for a site.
func FPMSocketPath(phpVersion, slug string) string {
	return fmt.Sprintf("/run/php/larapanel-%s-%s.sock", NormalizePHPVersion(phpVersion), slug)
}

// Site represents a managed Laravel application.
type Site struct {
	ID                int64     `json:"id"`
	Name              string    `json:"name"`
	Slug              string    `json:"slug"`
	Domain            string    `json:"domain"`
	Aliases           []string  `json:"aliases"`
	ForceHTTPS        bool      `json:"force_https"`
	RepoURL           string    `json:"repo_url"`
	Branch            string    `json:"branch"`
	DeployKeyPub      string    `json:"deploy_key_pub"`
	AutoDeploy        bool      `json:"auto_deploy"`
	PHPVersion        string    `json:"php_version"`
	FPMMaxChildren    int       `json:"fpm_max_children"`
	FPMMemoryLimitMB  int       `json:"fpm_memory_limit_mb"`
	NodeBuildEnabled  bool      `json:"node_build_enabled"`
	NodeBuildCommand  string    `json:"node_build_command"`
	RunMigrations     bool      `json:"run_migrations"`
	KeepReleases      int       `json:"keep_releases"`
	CurrentRelease    string    `json:"current_release"`
	MaintenanceMode   bool      `json:"maintenance_mode"`
	MaintenanceSecret string    `json:"maintenance_secret,omitempty"`
	SchedulerEnabled  bool      `json:"scheduler_enabled"`
	NightwatchEnabled bool      `json:"nightwatch_enabled"`
	NightwatchPort    int       `json:"nightwatch_port"`
	RedisDBIndex      int       `json:"redis_db_index"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// Deployment represents a single release or rollback attempt.
type Deployment struct {
	ID            int64      `json:"id"`
	SiteID        int64      `json:"site_id"`
	ReleaseName   string     `json:"release_name"`
	CommitSHA     string     `json:"commit_sha"`
	CommitMessage string     `json:"commit_message"`
	CommitAuthor  string     `json:"commit_author"`
	TriggerType   string     `json:"trigger_type"`
	Status        string     `json:"status"`
	IsRetained    bool       `json:"is_retained"`
	LogPath       string     `json:"log_path,omitempty"`
	ErrorMessage  string     `json:"error_message,omitempty"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	DurationMS    int64      `json:"duration_ms"`
	CreatedAt     time.Time  `json:"created_at"`
}

// QueueWorker defines a Supervisor-managed Laravel queue:work process group.
type QueueWorker struct {
	ID            int64     `json:"id"`
	SiteID        int64     `json:"site_id"`
	Name          string    `json:"name"`
	Connection    string    `json:"connection"`
	Queue         string    `json:"queue"`
	NumProcs      int       `json:"numprocs"`
	Tries         int       `json:"tries"`
	Timeout       int       `json:"timeout"`
	Sleep         int       `json:"sleep"`
	MaxTime       int       `json:"max_time"`
	MemoryLimitMB int       `json:"memory_limit_mb"`
	StopWaitSecs  int       `json:"stopwaitsecs"`
	AutoStart     bool      `json:"auto_start"`
	RuntimeStatus string    `json:"runtime_status,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// NightwatchAgent defines a Supervisor-managed Laravel nightwatch:agent daemon per site.
type NightwatchAgent struct {
	SiteID        int64     `json:"site_id"`
	Enabled       bool      `json:"enabled"`
	ListenPort    int       `json:"listen_port"`
	StopWaitSecs  int       `json:"stopwaitsecs"`
	RuntimeStatus string    `json:"runtime_status,omitempty"`
	HasToken      bool      `json:"has_token"`
	TokenPreview  string    `json:"token_preview,omitempty"`
	EnvIngestURI  string    `json:"env_ingest_uri,omitempty"`
	EnvInSync     bool      `json:"env_in_sync"`
	ProgramName   string    `json:"program_name"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

// DatabaseRecord represents a managed PostgreSQL or MariaDB database & user.
type DatabaseRecord struct {
	ID         int64     `json:"id"`
	SiteID     *int64    `json:"site_id"`
	SiteName   string    `json:"site_name,omitempty"`
	Engine     string    `json:"engine"` // "postgres" | "mariadb"
	DBName     string    `json:"db_name"`
	DBUser     string    `json:"db_user"`
	Encoding   string    `json:"encoding"`
	Extensions []string  `json:"extensions"`
	SizeBytes  int64     `json:"size_bytes,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// ValidateSlug checks that slug matches ^[a-z0-9][a-z0-9-]{1,30}$.
func ValidateSlug(slug string) error {
	if !SlugRegex.MatchString(slug) {
		return fmt.Errorf("invalid slug %q: must match ^[a-z0-9][a-z0-9-]{1,30}$", slug)
	}
	return nil
}

// ValidateDomain checks that a domain hostname is valid.
func ValidateDomain(domain string) error {
	d := strings.ToLower(strings.TrimSpace(domain))
	if !DomainRegex.MatchString(d) {
		return fmt.Errorf("invalid domain %q", domain)
	}
	return nil
}

// ValidatePGIdentifier checks PostgreSQL database/role identifiers against SQL injection.
func ValidatePGIdentifier(ident string) error {
	if !IdentifierRegex.MatchString(ident) {
		return fmt.Errorf("invalid identifier %q: must match ^[a-z][a-z0-9_]{1,47}$", ident)
	}
	return nil
}

// AtomicWriteFile writes data to a temporary sibling file and renames it atomically.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
