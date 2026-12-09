package services

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

const maxLogTailReadBytes = 2 * 1024 * 1024 // Read at most last 2 MB to stay memory-safe on 4 GB VPS

var (
	logFilenameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,120}\.log$`)
	laravelLineRegex = regexp.MustCompile(`^\[(\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:[+-]\d{2}:\d{2}|Z)?)\]\s+([a-zA-Z0-9_-]+)\.([A-Z]+):\s*(.*)$`)
	atFileLineRegex  = regexp.MustCompile(`\bat\s+([^\s:()]+?\.php):(\d+)`)
	frameFileRegex   = regexp.MustCompile(`#0\s+([^\s:()]+?\.php)\((\d+)\)`)
)

// LogFileInfo describes a .log file under shared/storage/logs/.
type LogFileInfo struct {
	Name       string    `json:"name"`
	SizeBytes  int64     `json:"size_bytes"`
	ModifiedAt time.Time `json:"modified_at"`
}

// LogEntry represents a parsed Laravel/Monolog (or fallback plain) log entry.
type LogEntry struct {
	Timestamp   string `json:"timestamp"`
	Environment string `json:"environment,omitempty"`
	Level       string `json:"level"`
	Message     string `json:"message"`
	File        string `json:"file,omitempty"`
	Line        int    `json:"line,omitempty"`
	StackTrace  string `json:"stack_trace,omitempty"`
}

// LogQueryResponse holds parsed entries and level counts for a site's log file.
type LogQueryResponse struct {
	File        string         `json:"file"`
	SizeBytes   int64          `json:"size_bytes"`
	Truncated   bool           `json:"truncated"`
	LevelCounts map[string]int `json:"level_counts"`
	Entries     []LogEntry     `json:"entries"`
}

// LogService reads, parses, and truncates site log files in shared/storage/logs/.
type LogService struct {
	sysUser *sysuser.Manager
}

// NewLogService constructs a LogService.
func NewLogService(sysUser *sysuser.Manager) *LogService {
	return &LogService{sysUser: sysUser}
}

func (s *LogService) logsDir(slug string) string {
	return filepath.Join(s.sysUser.SiteRoot(slug), "shared", "storage", "logs")
}

// LogFilePath validates filename and returns its absolute path under shared/storage/logs/.
func (s *LogService) LogFilePath(slug, filename string) (string, error) {
	if err := model.ValidateSlug(slug); err != nil {
		return "", err
	}
	if !logFilenameRegex.MatchString(filename) || strings.Contains(filename, "..") {
		return "", fmt.Errorf("invalid log filename %q", filename)
	}
	return filepath.Join(s.logsDir(slug), filename), nil
}

// ListFiles lists all .log files in a site's shared/storage/logs directory, newest first.
func (s *LogService) ListFiles(slug string) ([]LogFileInfo, error) {
	if err := model.ValidateSlug(slug); err != nil {
		return nil, err
	}
	dir := s.logsDir(slug)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []LogFileInfo{}, nil
	}
	if err != nil {
		return nil, err
	}

	out := make([]LogFileInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !logFilenameRegex.MatchString(e.Name()) {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		out = append(out, LogFileInfo{
			Name:       e.Name(),
			SizeBytes:  info.Size(),
			ModifiedAt: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		// Prioritize laravel.log first, then newest modified
		if out[i].Name == "laravel.log" {
			return true
		}
		if out[j].Name == "laravel.log" {
			return false
		}
		return out[i].ModifiedAt.After(out[j].ModifiedAt)
	})
	return out, nil
}

// ReadEntries reads up to the last 2 MB of filename and parses structured log entries.
func (s *LogService) ReadEntries(slug, filename, levelFilter, search string, limit int) (*LogQueryResponse, error) {
	if filename == "" {
		filename = "laravel.log"
	}
	if limit <= 0 || limit > 300 {
		limit = 100
	}

	p, err := s.LogFilePath(slug, filename)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(p)
	if os.IsNotExist(err) {
		return &LogQueryResponse{
			File:        filename,
			SizeBytes:   0,
			LevelCounts: map[string]int{},
			Entries:     []LogEntry{},
		}, nil
	}
	if err != nil {
		return nil, err
	}

	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	truncated := false
	if info.Size() > maxLogTailReadBytes {
		truncated = true
		if _, err := f.Seek(info.Size()-maxLogTailReadBytes, io.SeekStart); err != nil {
			return nil, err
		}
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}

	entries, counts := ParseLaravelLog(string(raw), levelFilter, search, limit)
	return &LogQueryResponse{
		File:        filename,
		SizeBytes:   info.Size(),
		Truncated:   truncated,
		LevelCounts: counts,
		Entries:     entries,
	}, nil
}

// ClearLog truncates a site's log file to 0 bytes while preserving ownership and permissions.
func (s *LogService) ClearLog(slug, filename string) error {
	p, err := s.LogFilePath(slug, filename)
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return nil
	}
	return os.Truncate(p, 0)
}

// ParseLaravelLog parses Monolog/Laravel log text into structured entries (newest first) with level counts.
func ParseLaravelLog(content, levelFilter, search string, limit int) ([]LogEntry, map[string]int) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	parsed := make([]LogEntry, 0)
	var current *LogEntry
	var traceBuf []string

	flush := func() {
		if current == nil {
			return
		}
		if current.File == "" {
			current.File, current.Line = extractFileLine(current.Message)
		}
		if len(traceBuf) > 0 {
			trace := strings.TrimSpace(strings.Join(traceBuf, "\n"))
			current.StackTrace = trace
			if current.File == "" {
				current.File, current.Line = extractFileLine(trace)
			}
		}
		parsed = append(parsed, *current)
		current = nil
		traceBuf = nil
	}

	for _, line := range lines {
		if m := laravelLineRegex.FindStringSubmatch(line); m != nil {
			flush()
			current = &LogEntry{
				Timestamp:   m[1],
				Environment: m[2],
				Level:       strings.ToUpper(m[3]),
				Message:     strings.TrimSpace(m[4]),
			}
			continue
		}
		if current != nil {
			traceBuf = append(traceBuf, line)
		}
	}
	flush()

	// Fallback for non-Laravel logs (e.g. php-fpm.log, scheduler.log)
	if len(parsed) == 0 && strings.TrimSpace(content) != "" {
		for _, line := range lines {
			t := strings.TrimSpace(line)
			if t == "" {
				continue
			}
			lvl := "INFO"
			upper := strings.ToUpper(t)
			switch {
			case strings.Contains(upper, "FATAL") || strings.Contains(upper, "ERROR") || strings.Contains(upper, "EXCEPTION"):
				lvl = "ERROR"
			case strings.Contains(upper, "WARN"):
				lvl = "WARNING"
			}
			file, ln := extractFileLine(t)
			parsed = append(parsed, LogEntry{
				Level:   lvl,
				Message: t,
				File:    file,
				Line:    ln,
			})
		}
	}

	// Count totals per level before filtering
	counts := make(map[string]int)
	for _, e := range parsed {
		counts[e.Level]++
	}

	// Reverse to newest-first and apply level/search filters
	levelFilter = strings.ToUpper(strings.TrimSpace(levelFilter))
	searchLower := strings.ToLower(strings.TrimSpace(search))

	filtered := make([]LogEntry, 0, minInt(len(parsed), limit))
	for i := len(parsed) - 1; i >= 0; i-- {
		e := parsed[i]
		if !matchesLevel(e.Level, levelFilter) {
			continue
		}
		if searchLower != "" {
			haystack := strings.ToLower(e.Message + "\n" + e.File + "\n" + e.StackTrace)
			if !strings.Contains(haystack, searchLower) {
				continue
			}
		}
		filtered = append(filtered, e)
		if limit > 0 && len(filtered) >= limit {
			break
		}
	}
	return filtered, counts
}

func matchesLevel(level, filter string) bool {
	if filter == "" || filter == "ALL" {
		return true
	}
	if filter == "ERRORS" {
		return level == "ERROR" || level == "CRITICAL" || level == "ALERT" || level == "EMERGENCY"
	}
	return level == filter
}

func extractFileLine(text string) (string, int) {
	if m := atFileLineRegex.FindStringSubmatch(text); m != nil {
		ln, _ := strconv.Atoi(m[2])
		return trimReleasePrefix(m[1]), ln
	}
	if m := frameFileRegex.FindStringSubmatch(text); m != nil {
		ln, _ := strconv.Atoi(m[2])
		return trimReleasePrefix(m[1]), ln
	}
	return "", 0
}

func trimReleasePrefix(p string) string {
	// Shorten /var/www/sites/<slug>/releases/<rel>/app/... -> app/...
	if idx := strings.Index(p, "/releases/"); idx >= 0 {
		rest := p[idx+len("/releases/"):]
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			return rest[slash+1:]
		}
	}
	if idx := strings.Index(p, "/current/"); idx >= 0 {
		return p[idx+len("/current/"):]
	}
	return p
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
