package services

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

const (
	maxStoragePreviewBytes = 512 * 1024       // 512 KB text preview cap
	maxStorageUploadBytes  = 25 * 1024 * 1024 // 25 MB upload cap
)

var (
	safeEntryNameRegex = regexp.MustCompile(`^[a-zA-Z0-9._ -]{1,128}$`)
	protectedDirs      = map[string]bool{
		"":                         true,
		".":                        true,
		"app":                      true,
		"app/public":               true,
		"framework":                true,
		"framework/cache":          true,
		"framework/cache/data":     true,
		"framework/sessions":       true,
		"framework/views":          true,
		"logs":                     true,
	}
)

// StorageEntry represents a file or directory inside shared/storage/.
type StorageEntry struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	IsDir       bool      `json:"is_dir"`
	SizeBytes   int64     `json:"size_bytes"`
	ModifiedAt  time.Time `json:"modified_at"`
	MimeType    string    `json:"mime_type,omitempty"`
	PreviewKind string    `json:"preview_kind,omitempty"` // "image" | "text" | "pdf" | ""
}

// StorageListResult holds directory listing metadata for shared/storage/<path>.
type StorageListResult struct {
	Path      string         `json:"path"`
	Entries   []StorageEntry `json:"entries"`
	ItemCount int            `json:"item_count"`
}

// StoragePreview holds a text preview of a file in shared/storage/.
type StoragePreview struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Truncated bool   `json:"truncated"`
	Content   string `json:"content"`
}

// StorageService provides jailed file browsing, preview, upload, and deletion for site shared/storage/.
type StorageService struct {
	sysUser *sysuser.Manager
}

// NewStorageService constructs a StorageService.
func NewStorageService(sysUser *sysuser.Manager) *StorageService {
	return &StorageService{sysUser: sysUser}
}

func (s *StorageService) storageRoot(slug string) (string, error) {
	if err := model.ValidateSlug(slug); err != nil {
		return "", err
	}
	root := filepath.Join(s.sysUser.SiteRoot(slug), "shared", "storage")
	if err := os.MkdirAll(root, 0o750); err != nil {
		return "", err
	}
	return root, nil
}

// ResolveSafePath validates relPath and guarantees the resolved path stays inside shared/storage/.
func (s *StorageService) ResolveSafePath(slug, relPath string) (absPath string, cleanRel string, err error) {
	if strings.ContainsRune(relPath, '\x00') {
		return "", "", errors.New("invalid path")
	}
	root, err := s.storageRoot(slug)
	if err != nil {
		return "", "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolvedRoot = filepath.Clean(root)
	}

	trimmed := strings.TrimSpace(strings.ReplaceAll(relPath, "\\", "/"))
	trimmed = strings.TrimPrefix(trimmed, "/")
	cleaned := filepath.Clean(trimmed)
	if cleaned == "." {
		cleaned = ""
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", "", errors.New("path traversal is not allowed")
	}

	target := filepath.Join(resolvedRoot, cleaned)
	// Ensure target is equal to or strictly inside resolvedRoot.
	if target != resolvedRoot && !strings.HasPrefix(target, resolvedRoot+string(os.PathSeparator)) {
		return "", "", errors.New("path escapes storage root")
	}

	// If the path already exists, verify symlinks do not escape resolvedRoot.
	if _, statErr := os.Lstat(target); statErr == nil {
		realTarget, evalErr := filepath.EvalSymlinks(target)
		if evalErr != nil {
			return "", "", errors.New("cannot resolve symlink target")
		}
		if realTarget != resolvedRoot && !strings.HasPrefix(realTarget, resolvedRoot+string(os.PathSeparator)) {
			return "", "", errors.New("symlink escapes storage root")
		}
		target = realTarget
	}

	return target, filepath.ToSlash(cleaned), nil
}

// List returns directories and files in shared/storage/<relPath>.
func (s *StorageService) List(slug, relPath string) (*StorageListResult, error) {
	absPath, cleanRel, err := s.ResolveSafePath(slug, relPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("path is not a directory")
	}

	dirEntries, err := os.ReadDir(absPath)
	if err != nil {
		return nil, err
	}

	entries := make([]StorageEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		fi, ferr := de.Info()
		if ferr != nil {
			continue
		}
		entryRel := de.Name()
		if cleanRel != "" {
			entryRel = cleanRel + "/" + de.Name()
		}
		se := StorageEntry{
			Name:       de.Name(),
			Path:       entryRel,
			IsDir:      de.IsDir(),
			SizeBytes:  fi.Size(),
			ModifiedAt: fi.ModTime().UTC(),
		}
		if !de.IsDir() {
			se.MimeType, se.PreviewKind = detectPreviewKind(de.Name())
		}
		entries = append(entries, se)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	return &StorageListResult{
		Path:      cleanRel,
		Entries:   entries,
		ItemCount: len(entries),
	}, nil
}

// PreviewText reads up to 512 KB of a text file for inline inspection.
func (s *StorageService) PreviewText(slug, relPath string) (*StoragePreview, error) {
	absPath, cleanRel, err := s.ResolveSafePath(slug, relPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New("cannot preview a directory")
	}

	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	limited := io.LimitReader(f, maxStoragePreviewBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	truncated := false
	if len(raw) > maxStoragePreviewBytes {
		raw = raw[:maxStoragePreviewBytes]
		truncated = true
	}
	if !utf8.Valid(raw) {
		return nil, errors.New("binary file cannot be previewed as text; download instead")
	}

	return &StoragePreview{
		Path:      cleanRel,
		Name:      filepath.Base(absPath),
		SizeBytes: info.Size(),
		Truncated: truncated,
		Content:   string(raw),
	}, nil
}

// Mkdir creates a new directory under shared/storage/<relPath>/<name>.
func (s *StorageService) Mkdir(slug, relPath, name string) (string, error) {
	name = strings.TrimSpace(name)
	if !safeEntryNameRegex.MatchString(name) || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("invalid folder name %q", name)
	}
	parentAbs, cleanParent, err := s.ResolveSafePath(slug, relPath)
	if err != nil {
		return "", err
	}
	target := filepath.Join(parentAbs, name)
	if err := os.MkdirAll(target, 0o750); err != nil {
		return "", err
	}
	_ = s.sysUser.ApplySitePermissions(slug)
	if cleanParent == "" {
		return name, nil
	}
	return cleanParent + "/" + name, nil
}

// SaveUpload writes an uploaded file into shared/storage/<relPath>/<filename>.
func (s *StorageService) SaveUpload(slug, relPath, filename string, r io.Reader) (*StorageEntry, error) {
	base := filepath.Base(strings.TrimSpace(filename))
	if !safeEntryNameRegex.MatchString(base) || base == "." || base == ".." {
		return nil, fmt.Errorf("invalid filename %q", filename)
	}
	parentAbs, cleanParent, err := s.ResolveSafePath(slug, relPath)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(parentAbs, base)
	tmp := target + ".upload.tmp"

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(f, io.LimitReader(r, maxStorageUploadBytes+1))
	_ = f.Close()
	if err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	if n > maxStorageUploadBytes {
		_ = os.Remove(tmp)
		return nil, errors.New("file exceeds 25 MB upload limit")
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}

	_ = s.sysUser.ChownSite(target, sysuser.Username(slug))
	_ = s.sysUser.ApplySitePermissions(slug)

	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	entryRel := base
	if cleanParent != "" {
		entryRel = cleanParent + "/" + base
	}
	mt, pk := detectPreviewKind(base)
	return &StorageEntry{
		Name:        base,
		Path:        entryRel,
		IsDir:       false,
		SizeBytes:   info.Size(),
		ModifiedAt:  info.ModTime().UTC(),
		MimeType:    mt,
		PreviewKind: pk,
	}, nil
}

// Delete removes a file or non-core directory inside shared/storage/.
func (s *StorageService) Delete(slug, relPath string) error {
	absPath, cleanRel, err := s.ResolveSafePath(slug, relPath)
	if err != nil {
		return err
	}
	if protectedDirs[cleanRel] {
		return fmt.Errorf("cannot delete protected Laravel storage directory %q", cleanRel)
	}
	return os.RemoveAll(absPath)
}

func detectPreviewKind(name string) (mimeType, kind string) {
	ext := strings.ToLower(filepath.Ext(name))
	mimeType = mime.TypeByExtension(ext)
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".bmp":
		return mimeType, "image"
	case ".pdf":
		return "application/pdf", "pdf"
	case ".txt", ".log", ".json", ".csv", ".xml", ".md", ".yml", ".yaml", ".ini", ".env", ".html", ".css", ".js", ".php", ".sql":
		if mimeType == "" {
			mimeType = "text/plain"
		}
		return mimeType, "text"
	default:
		if strings.HasPrefix(mimeType, "text/") {
			return mimeType, "text"
		}
		return mimeType, ""
	}
}
