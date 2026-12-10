package services

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"larapanel/internal/model"
)

const phpFPMTuningINI = `opcache.enable=1
opcache.memory_consumption=128
opcache.interned_strings_buffer=16
opcache.max_accelerated_files=10000
opcache.revalidate_freq=2
realpath_cache_size=4096K
realpath_cache_ttl=600
expose_php=Off
`

// PHPVersionInfo describes one supported PHP runtime (8.3, 8.4, 8.5) on the host.
type PHPVersionInfo struct {
	Version    string `json:"version"`
	Installed  bool   `json:"installed"`
	CLIVersion string `json:"cli_version,omitempty"`
	FPMActive  bool   `json:"fpm_active"`
	FPMState   string `json:"fpm_state"`
	SitesCount int    `json:"sites_count"`
}

// PHPService inspects, installs, and manages PHP 8.3–8.5 runtimes.
type PHPService struct {
	db         *sql.DB
	phpBaseDir string
	devMode    bool
	installMu  sync.Mutex
}

// NewPHPService constructs a PHPService.
func NewPHPService(db *sql.DB, phpBaseDir string, devMode bool) *PHPService {
	if strings.TrimSpace(phpBaseDir) == "" {
		phpBaseDir = "/etc/php"
	}
	return &PHPService{
		db:         db,
		phpBaseDir: strings.TrimRight(phpBaseDir, "/"),
		devMode:    devMode,
	}
}

// IsInstalled checks if both CLI and FPM binaries for the given PHP version exist on the host.
func (s *PHPService) IsInstalled(version string) bool {
	ver := model.NormalizePHPVersion(version)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return false
	}
	if s.devMode {
		return true
	}
	_, cliErr := os.Stat(model.PHPBinary(ver))
	_, fpmErr := os.Stat(fmt.Sprintf("/usr/sbin/php-fpm%s", ver))
	return cliErr == nil && fpmErr == nil
}

// ListVersions returns status for all supported PHP versions (8.3, 8.4, 8.5).
func (s *PHPService) ListVersions(ctx context.Context) ([]PHPVersionInfo, error) {
	counts := make(map[string]int)
	rows, err := s.db.Query(`SELECT php_version, COUNT(*) FROM sites GROUP BY php_version`)
	if err == nil {
		for rows.Next() {
			var ver string
			var cnt int
			if rows.Scan(&ver, &cnt) == nil {
				counts[model.NormalizePHPVersion(ver)] += cnt
			}
		}
		_ = rows.Close()
	}

	out := make([]PHPVersionInfo, 0, len(model.SupportedPHPVersions))
	for _, ver := range model.SupportedPHPVersions {
		info := PHPVersionInfo{
			Version:    ver,
			SitesCount: counts[ver],
			FPMState:   "not-installed",
		}

		if s.devMode {
			info.Installed = true
			info.CLIVersion = ver + ".0-dev"
			info.FPMActive = ver == "8.3"
			if info.FPMActive {
				info.FPMState = "active"
			} else {
				info.FPMState = "dev-mode"
			}
			out = append(out, info)
			continue
		}

		bin := model.PHPBinary(ver)
		fpmBin := fmt.Sprintf("/usr/sbin/php-fpm%s", ver)
		if _, err := os.Stat(bin); err == nil {
			if _, ferr := os.Stat(fpmBin); ferr == nil {
				info.Installed = true
			}
		}

		if info.Installed {
			cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if raw, err := exec.CommandContext(cctx, bin, "-r", "echo PHP_VERSION;").Output(); err == nil {
				info.CLIVersion = strings.TrimSpace(string(raw))
			}
			cancel()

			sctx, scancel := context.WithTimeout(ctx, 2*time.Second)
			raw, _ := exec.CommandContext(sctx, "systemctl", "is-active", fmt.Sprintf("php%s-fpm", ver)).Output()
			scancel()
			state := strings.TrimSpace(string(raw))
			if state == "" {
				state = "inactive"
			}
			info.FPMState = state
			info.FPMActive = state == "active"
		}
		out = append(out, info)
	}
	return out, nil
}

// InstallVersion installs a supported PHP runtime (8.3, 8.4, or 8.5) via Ondrej PPA and enables php<ver>-fpm.
func (s *PHPService) InstallVersion(ctx context.Context, version string) error {
	ver := model.NormalizePHPVersion(version)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return err
	}
	if s.devMode {
		return nil
	}

	s.installMu.Lock()
	defer s.installMu.Unlock()

	instCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	// Ensure ppa:ondrej/php is configured on Ubuntu 24.04 so PHP 8.3, 8.4, and 8.5 packages exist.
	hasOndrej := false
	if matches, _ := filepath.Glob("/etc/apt/sources.list.d/*ondrej*"); len(matches) > 0 {
		hasOndrej = true
	}
	if !hasOndrej {
		if out, err := runApt(instCtx, "apt-get", "update", "-y"); err != nil {
			return fmt.Errorf("apt-get update: %w (%s)", err, out)
		}
		if out, err := runApt(instCtx, "apt-get", "install", "-y", "--no-install-recommends", "software-properties-common"); err != nil {
			return fmt.Errorf("install software-properties-common: %w (%s)", err, out)
		}
		if out, err := runApt(instCtx, "add-apt-repository", "-y", "ppa:ondrej/php"); err != nil {
			return fmt.Errorf("add ppa:ondrej/php: %w (%s)", err, out)
		}
	}

	if out, err := runApt(instCtx, "apt-get", "update", "-y"); err != nil {
		return fmt.Errorf("apt-get update: %w (%s)", err, out)
	}

	pkgs := []string{
		fmt.Sprintf("php%s-fpm", ver),
		fmt.Sprintf("php%s-cli", ver),
		fmt.Sprintf("php%s-common", ver),
		fmt.Sprintf("php%s-pgsql", ver),
		fmt.Sprintf("php%s-mysql", ver),
		fmt.Sprintf("php%s-sqlite3", ver),
		fmt.Sprintf("php%s-mbstring", ver),
		fmt.Sprintf("php%s-xml", ver),
		fmt.Sprintf("php%s-curl", ver),
		fmt.Sprintf("php%s-zip", ver),
		fmt.Sprintf("php%s-bcmath", ver),
		fmt.Sprintf("php%s-intl", ver),
		fmt.Sprintf("php%s-gd", ver),
	}
	args := append([]string{"install", "-y", "--no-install-recommends"}, pkgs...)
	if out, err := runApt(instCtx, "apt-get", args...); err != nil {
		return fmt.Errorf("install php%s packages: %w (%s)", ver, err, out)
	}

	// Optional packages: redis PECL extension, and opcache (built into core in PHP 8.5+).
	_, _ = runApt(instCtx, "apt-get", "install", "-y", "--no-install-recommends", fmt.Sprintf("php%s-redis", ver))
	if ver != "8.5" {
		_, _ = runApt(instCtx, "apt-get", "install", "-y", "--no-install-recommends", fmt.Sprintf("php%s-opcache", ver))
	}

	iniPath := filepath.Join(s.phpBaseDir, ver, "fpm", "conf.d", "99-larapanel.ini")
	if err := model.AtomicWriteFile(iniPath, []byte(phpFPMTuningINI), 0o644); err != nil {
		return fmt.Errorf("write php%s tuning ini: %w", ver, err)
	}

	unit := fmt.Sprintf("php%s-fpm", ver)
	if out, err := exec.CommandContext(instCtx, "systemctl", "enable", "--now", unit).CombinedOutput(); err != nil {
		return fmt.Errorf("enable %s: %w (%s)", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RestartFPM restarts php<version>-fpm.
func (s *PHPService) RestartFPM(ctx context.Context, version string) error {
	ver := model.NormalizePHPVersion(version)
	if err := model.ValidatePHPVersion(ver); err != nil {
		return err
	}
	if s.devMode {
		return nil
	}
	unit := fmt.Sprintf("php%s-fpm", ver)
	out, err := exec.CommandContext(ctx, "systemctl", "restart", unit).CombinedOutput()
	if err != nil {
		return fmt.Errorf("restart %s: %w (%s)", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runApt(ctx context.Context, bin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if len(text) > 800 {
		text = text[len(text)-800:]
	}
	return text, err
}
