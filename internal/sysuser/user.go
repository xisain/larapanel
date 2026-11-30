package sysuser

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"larapanel/internal/model"
)

// Manager provisions isolated Linux site users (lp-<slug>) and directory trees.
type Manager struct {
	sitesDir string
	devMode  bool
}

// NewManager constructs a site user/directory manager.
func NewManager(sitesDir string, devMode bool) *Manager {
	return &Manager{
		sitesDir: strings.TrimRight(sitesDir, "/"),
		devMode:  devMode,
	}
}

// Username returns the isolated system username for a site slug.
func Username(slug string) string {
	return "lp-" + slug
}

// SiteRoot returns /var/www/sites/<slug>.
func (m *Manager) SiteRoot(slug string) string {
	return filepath.Join(m.sitesDir, slug)
}

// Provision creates the lp-<slug> user (in prod), directory layout, and private SSH deploy key.
func (m *Manager) Provision(ctx context.Context, slug, privKeyPEM string) error {
	if err := model.ValidateSlug(slug); err != nil {
		return err
	}
	uname := Username(slug)
	root := m.SiteRoot(slug)

	if !m.devMode {
		if _, err := user.Lookup(uname); err != nil {
			cmd := exec.CommandContext(ctx, "useradd",
				"--system",
				"--home-dir", root,
				"--shell", "/usr/sbin/nologin",
				"--user-group",
				uname,
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("useradd %s: %w (%s)", uname, err, strings.TrimSpace(string(out)))
			}
		}
	}

	dirs := []string{
		root,
		filepath.Join(root, "releases"),
		filepath.Join(root, "ssh"),
		filepath.Join(root, "shared"),
		filepath.Join(root, "shared", "storage"),
		filepath.Join(root, "shared", "storage", "app", "public"),
		filepath.Join(root, "shared", "storage", "framework", "cache", "data"),
		filepath.Join(root, "shared", "storage", "framework", "sessions"),
		filepath.Join(root, "shared", "storage", "framework", "views"),
		filepath.Join(root, "shared", "storage", "logs"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return fmt.Errorf("mkdir %s: %w", d, err)
		}
	}

	keyPath := filepath.Join(root, "ssh", "id_ed25519")
	if privKeyPEM != "" {
		if err := model.AtomicWriteFile(keyPath, []byte(privKeyPEM), 0o600); err != nil {
			return fmt.Errorf("write deploy key: %w", err)
		}
	}

	envPath := filepath.Join(root, "shared", ".env")
	if _, err := os.Stat(envPath); os.IsNotExist(err) {
		if err := model.AtomicWriteFile(envPath, []byte(""), 0o600); err != nil {
			return fmt.Errorf("create empty .env: %w", err)
		}
	}

	return m.ApplySitePermissions(slug)
}

func (m *Manager) lookupUserAndCaddyGID(slug string) (uid int, gid int, caddyGID int, err error) {
	if m.devMode {
		u := os.Getuid()
		g := os.Getgid()
		return u, g, g, nil
	}
	u, err := user.Lookup(Username(slug))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("lookup user %s: %w", Username(slug), err)
	}
	uid, _ = strconv.Atoi(u.Uid)
	gid, _ = strconv.Atoi(u.Gid)
	caddyGID = gid
	if cg, gerr := user.LookupGroup("caddy"); gerr == nil {
		caddyGID, _ = strconv.Atoi(cg.Gid)
	}
	return uid, gid, caddyGID, nil
}

// ApplySitePermissions sets least-privilege ownership and permissions so the running Caddy daemon
// (primary group caddy) can traverse to public/ and public/storage/ without reading .env, ssh/, or repo.git/.
func (m *Manager) ApplySitePermissions(slug string) error {
	if err := model.ValidateSlug(slug); err != nil {
		return err
	}
	if m.devMode {
		return nil
	}
	uid, gid, caddyGID, err := m.lookupUserAndCaddyGID(slug)
	if err != nil {
		return err
	}
	root := m.SiteRoot(slug)

	chownPerm := func(p string, g int, mode os.FileMode) {
		if _, err := os.Lstat(p); err == nil {
			_ = os.Chown(p, uid, g)
			_ = os.Chmod(p, mode)
		}
	}

	chownPerm(root, caddyGID, 0o750)
	chownPerm(filepath.Join(root, "releases"), caddyGID, 0o750)

	// Traverse-only (0710) for shared/storage/app so Caddy can follow public/storage symlinks without listing private files.
	chownPerm(filepath.Join(root, "shared"), caddyGID, 0o710)
	chownPerm(filepath.Join(root, "shared", "storage"), caddyGID, 0o710)
	chownPerm(filepath.Join(root, "shared", "storage", "app"), caddyGID, 0o710)
	chownPerm(filepath.Join(root, "shared", "storage", "app", "public"), caddyGID, 0o750)

	// Strictly isolated to lp-<slug>:lp-<slug>
	for _, privDir := range []string{
		filepath.Join(root, "shared", "storage", "framework"),
		filepath.Join(root, "shared", "storage", "logs"),
	} {
		if _, err := os.Stat(privDir); err == nil {
			_ = m.chownTree(privDir, uid, gid)
			_ = os.Chmod(privDir, 0o750)
		}
	}
	chownPerm(filepath.Join(root, "shared", ".env"), gid, 0o600)
	if sshDir := filepath.Join(root, "ssh"); true {
		if _, err := os.Stat(sshDir); err == nil {
			_ = m.chownTree(sshDir, uid, gid)
			_ = os.Chmod(sshDir, 0o700)
			chownPerm(filepath.Join(sshDir, "id_ed25519"), gid, 0o600)
		}
	}
	if repoDir := filepath.Join(root, "repo.git"); true {
		if _, err := os.Stat(repoDir); err == nil {
			_ = m.chownTree(repoDir, uid, gid)
			_ = os.Chmod(repoDir, 0o700)
		}
	}
	return nil
}

// ChownRelease assigns lp-<slug>:lp-<slug> across the release tree, then grants lp-<slug>:caddy
// read/traverse permissions on the release root and public/ directory for Caddy static serving.
func (m *Manager) ChownRelease(releaseDir, slug string) error {
	if err := model.ValidateSlug(slug); err != nil {
		return err
	}
	if m.devMode {
		return nil
	}
	uid, gid, caddyGID, err := m.lookupUserAndCaddyGID(slug)
	if err != nil {
		return err
	}
	if err := m.chownTree(releaseDir, uid, gid); err != nil {
		return err
	}
	_ = os.Chown(releaseDir, uid, caddyGID)
	_ = os.Chmod(releaseDir, 0o750)

	pubDir := filepath.Join(releaseDir, "public")
	if _, err := os.Stat(pubDir); err == nil {
		return filepath.WalkDir(pubDir, func(p string, d os.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.Type()&os.ModeSymlink != 0 {
				return os.Lchown(p, uid, caddyGID)
			}
			if err := os.Chown(p, uid, caddyGID); err != nil {
				return err
			}
			if d.IsDir() {
				return os.Chmod(p, 0o750)
			}
			return os.Chmod(p, 0o640)
		})
	}
	return nil
}

func (m *Manager) chownTree(path string, uid, gid int) error {
	return filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return os.Lchown(p, uid, gid)
		}
		return os.Chown(p, uid, gid)
	})
}

// ChownSite recursively assigns ownership of path to uname.
func (m *Manager) ChownSite(path, uname string) error {
	if m.devMode {
		return nil
	}
	u, err := user.Lookup(uname)
	if err != nil {
		return fmt.Errorf("lookup user %s: %w", uname, err)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return m.chownTree(path, uid, gid)
}

// LookupUIDGID returns numeric uid/gid for lp-<slug> or current process uid/gid in devMode.
func (m *Manager) LookupUIDGID(slug string) (uint32, uint32, error) {
	if m.devMode {
		return uint32(os.Getuid()), uint32(os.Getgid()), nil
	}
	u, err := user.Lookup(Username(slug))
	if err != nil {
		return 0, 0, err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return uint32(uid), uint32(gid), nil
}

// Deprovision removes the site directory tree and system user.
func (m *Manager) Deprovision(ctx context.Context, slug string) error {
	if err := model.ValidateSlug(slug); err != nil {
		return err
	}
	root := m.SiteRoot(slug)
	if err := os.RemoveAll(root); err != nil {
		return fmt.Errorf("remove site dir %s: %w", root, err)
	}
	if !m.devMode {
		uname := Username(slug)
		if _, err := user.Lookup(uname); err == nil {
			_ = exec.CommandContext(ctx, "userdel", uname).Run()
		}
	}
	return nil
}
