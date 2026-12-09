package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"larapanel/internal/crypto"
	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

const (
	maxArtisanCommandLen = 500
	maxArtisanOutputLen  = 256 * 1024
)

var (
	artisanSubcmdRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9:_-]*$`)
	blockedArtisanCmds = map[string]bool{
		"tinker":           true,
		"serve":            true,
		"pail":             true,
		"horizon":          true,
		"queue:work":       true,
		"queue:listen":     true,
		"schedule:work":    true,
		"octane:start":     true,
		"reverb:start":     true,
		"nightwatch:agent": true,
	}
)

// ArtisanResult holds output from executing an Artisan command.
type ArtisanResult struct {
	Command           string `json:"command"`
	ExitCode          int    `json:"exit_code"`
	Output            string `json:"output"`
	DurationMS        int64  `json:"duration_ms"`
	MaintenanceMode   *bool  `json:"maintenance_mode,omitempty"`
	MaintenanceSecret string `json:"maintenance_secret,omitempty"`
}

// ArtisanService runs php artisan commands as the site's isolated user without invoking a shell.
type ArtisanService struct {
	sysUser *sysuser.Manager
	devMode bool
}

// NewArtisanService constructs an ArtisanService.
func NewArtisanService(sysUser *sysuser.Manager, devMode bool) *ArtisanService {
	return &ArtisanService{sysUser: sysUser, devMode: devMode}
}

// ParseArtisanCommand parses and strictly validates a user-entered Artisan command string.
// Accepts either `db:seed --class=UserSeeder` or `php artisan db:seed --class=UserSeeder`.
// Returns the argument slice after `artisan` (with `--no-interaction` appended if missing).
func ParseArtisanCommand(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("command cannot be empty")
	}
	if len(trimmed) > maxArtisanCommandLen {
		return nil, fmt.Errorf("command too long (max %d chars)", maxArtisanCommandLen)
	}
	if strings.ContainsAny(trimmed, "\r\n\x00;|&$`><") {
		return nil, errors.New("shell operators (;, |, &, $, `, >, <) are not allowed; only php artisan commands are permitted")
	}

	tokens, err := splitCommandTokens(trimmed)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, errors.New("command cannot be empty")
	}

	// Allow optional leading "php artisan" or "artisan" prefix; reject any other "php ..." invocation.
	if strings.EqualFold(tokens[0], "php") {
		if len(tokens) < 3 || tokens[1] != "artisan" {
			return nil, errors.New("only php artisan commands are allowed")
		}
		tokens = tokens[2:]
	} else if tokens[0] == "artisan" {
		if len(tokens) < 2 {
			return nil, errors.New("artisan subcommand is required (e.g. list, about, db:seed)")
		}
		tokens = tokens[1:]
	}

	subcmd := tokens[0]
	if !artisanSubcmdRegex.MatchString(subcmd) {
		return nil, fmt.Errorf("invalid artisan command %q", subcmd)
	}
	if blockedArtisanCmds[strings.ToLower(subcmd)] {
		return nil, fmt.Errorf("artisan command %q is interactive or long-running and cannot be run in the web shell", subcmd)
	}

	hasNoInteraction := false
	for _, tok := range tokens[1:] {
		if tok == "--no-interaction" || tok == "-n" {
			hasNoInteraction = true
			break
		}
	}
	if !hasNoInteraction {
		tokens = append(tokens, "--no-interaction")
	}
	return tokens, nil
}

func splitCommandTokens(input string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	var quote rune

	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if quote != 0 {
			if ch == '\\' && quote == '"' && i+1 < len(runes) {
				next := runes[i+1]
				if next == '"' || next == '\\' {
					cur.WriteRune(next)
					i++
					continue
				}
			}
			if ch == quote {
				quote = 0
				continue
			}
			cur.WriteRune(ch)
			continue
		}

		switch ch {
		case ' ', '\t':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '"', '\'':
			quote = ch
			inToken = true
		default:
			cur.WriteRune(ch)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote in command")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

// Run executes a preset action (`migrate`, `optimize:clear`, `optimize`, `storage:link`, `down`, `up`, `queue:restart`).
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

	return s.execArtisan(ctx, slug, phpVersion, args, maintState, maintSecret)
}

// RunCustom validates and runs an arbitrary non-daemon `php artisan <...>` command without invoking a shell.
func (s *ArtisanService) RunCustom(ctx context.Context, slug, phpVersion, rawCommand string) (*ArtisanResult, error) {
	parsed, err := ParseArtisanCommand(rawCommand)
	if err != nil {
		return nil, err
	}
	args := append([]string{"artisan"}, parsed...)

	var maintState *bool
	var maintSecret string
	if strings.EqualFold(parsed[0], "up") {
		f := false
		maintState = &f
	} else if strings.EqualFold(parsed[0], "down") {
		t := true
		maintState = &t
		for _, tok := range parsed[1:] {
			if strings.HasPrefix(tok, "--secret=") {
				maintSecret = strings.TrimPrefix(tok, "--secret=")
			}
		}
	}

	return s.execArtisan(ctx, slug, phpVersion, args, maintState, maintSecret)
}

func (s *ArtisanService) execArtisan(ctx context.Context, slug, phpVersion string, args []string, maintState *bool, maintSecret string) (*ArtisanResult, error) {
	currentDir := filepath.Join(s.sysUser.SiteRoot(slug), "current")
	artisanPath := filepath.Join(currentDir, "artisan")
	ver := model.NormalizePHPVersion(phpVersion)
	displayCmd := fmt.Sprintf("php%s %s", ver, strings.Join(args, " "))

	if s.devMode {
		if _, err := os.Stat(artisanPath); os.IsNotExist(err) {
			return &ArtisanResult{
				Command:           displayCmd,
				ExitCode:          0,
				Output:            fmt.Sprintf("[dev-mode] simulated `%s` (no deployed release at %s)", displayCmd, currentDir),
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
	phpBin := model.PHPBinary(ver)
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
			return nil, fmt.Errorf("run artisan: %w", err)
		}
	}

	outStr := string(out)
	if len(outStr) > maxArtisanOutputLen {
		outStr = outStr[:maxArtisanOutputLen] + "\n... [output truncated at 256 KB]"
	}

	return &ArtisanResult{
		Command:           displayCmd,
		ExitCode:          exitCode,
		Output:            outStr,
		DurationMS:        time.Since(start).Milliseconds(),
		MaintenanceMode:   maintState,
		MaintenanceSecret: maintSecret,
	}, nil
}
