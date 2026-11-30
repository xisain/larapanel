package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"larapanel/internal/crypto"
	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

// ArtisanResult holds output from executing a whitelisted Artisan command.
type ArtisanResult struct {
	Command           string `json:"command"`
	ExitCode          int    `json:"exit_code"`
	Output            string `json:"output"`
	DurationMS        int64  `json:"duration_ms"`
	MaintenanceMode   *bool  `json:"maintenance_mode,omitempty"`
	MaintenanceSecret string `json:"maintenance_secret,omitempty"`
}

// ArtisanService runs strictly whitelisted php artisan commands as the site's isolated user.
type ArtisanService struct {
	sysUser *sysuser.Manager
	devMode bool
}

// NewArtisanService constructs an ArtisanService.
func NewArtisanService(sysUser *sysuser.Manager, devMode bool) *ArtisanService {
	return &ArtisanService{sysUser: sysUser, devMode: devMode}
}

// Run executes a whitelisted action (`migrate`, `optimize:clear`, `optimize`, `storage:link`, `down`, `up`, `queue:restart`) using the site's PHP version.
func (s *ArtisanService) Run(ctx context.Context, slug, phpVersion, action string) (*ArtisanResult, error) {
	var args []string
	var maintSecret string
	var maintState *bool

	switch action {
	case "migrate":
		args = []string{"artisan", "migrate", "--force", "--no-interaction"}
	case "optimize:clear":
		args = []string{"artisan", "optimize:clear", "--no-interaction"}
	case "optimize":
		args = []string{"artisan", "optimize", "--no-interaction"}
	case "storage:link":
		args = []string{"artisan", "storage:link", "--no-interaction"}
	case "queue:restart":
		args = []string{"artisan", "queue:restart", "--no-interaction"}
	case "down":
		secret, err := crypto.RandomHex(16)
		if err != nil {
			return nil, err
		}
		maintSecret = secret
		t := true
		maintState = &t
		args = []string{"artisan", "down", "--secret=" + secret, "--render=errors::503", "--no-interaction"}
	case "up":
		f := false
		maintState = &f
		args = []string{"artisan", "up", "--no-interaction"}
	default:
		return nil, fmt.Errorf("unsupported artisan action %q", action)
	}

	currentDir := filepath.Join(s.sysUser.SiteRoot(slug), "current")
	artisanPath := filepath.Join(currentDir, "artisan")

	if s.devMode {
		if _, err := os.Stat(artisanPath); os.IsNotExist(err) {
			return &ArtisanResult{
				Command:           "php " + strings.Join(args, " "),
				ExitCode:          0,
				Output:            fmt.Sprintf("[dev-mode] simulated `php %s` (no deployed release at %s)", strings.Join(args, " "), currentDir),
				DurationMS:        5,
				MaintenanceMode:   maintState,
				MaintenanceSecret: maintSecret,
			}, nil
		}
	}

	if _, err := os.Stat(artisanPath); err != nil {
		return nil, fmt.Errorf("no active release found at %s (deploy first)", currentDir)
	}

	execCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	start := time.Now()
	phpBin := model.PHPBinary(phpVersion)
	cmd := exec.CommandContext(execCtx, phpBin, args...)
	cmd.Dir = currentDir
	if !s.devMode {
		uid, gid, err := s.sysUser.LookupUIDGID(slug)
		if err != nil {
			return nil, fmt.Errorf("lookup site user: %w", err)
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Credential: &syscall.Credential{Uid: uid, Gid: gid},
		}
	}

	out, err := cmd.CombinedOutput()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return nil, fmt.Errorf("run artisan %s: %w", action, err)
		}
	}

	return &ArtisanResult{
		Command:           "php " + strings.Join(args, " "),
		ExitCode:          exitCode,
		Output:            string(out),
		DurationMS:        time.Since(start).Milliseconds(),
		MaintenanceMode:   maintState,
		MaintenanceSecret: maintSecret,
	}, nil
}
