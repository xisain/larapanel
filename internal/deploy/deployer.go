package deploy

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"larapanel/internal/fpm"
	"larapanel/internal/model"
	"larapanel/internal/sysuser"
)

// Deployer executes zero-downtime atomic Laravel deployments and 1-click rollbacks.
type Deployer struct {
	db      *sql.DB
	logsDir string
	sysUser *sysuser.Manager
	fpm     *fpm.Manager
	hub     *LogHub
	devMode bool

	locksMu sync.Mutex
	locks   map[int64]*sync.Mutex
}

// NewDeployer constructs a Deployer.
func NewDeployer(db *sql.DB, logsDir string, sysUser *sysuser.Manager, fpmMgr *fpm.Manager, hub *LogHub, devMode bool) *Deployer {
	return &Deployer{
		db:      db,
		logsDir: logsDir,
		sysUser: sysUser,
		fpm:     fpmMgr,
		hub:     hub,
		devMode: devMode,
		locks:   make(map[int64]*sync.Mutex),
	}
}

func (d *Deployer) siteLock(siteID int64) *sync.Mutex {
	d.locksMu.Lock()
	defer d.locksMu.Unlock()
	m, ok := d.locks[siteID]
	if !ok {
		m = &sync.Mutex{}
		d.locks[siteID] = m
	}
	return m
}

// StartDeployment creates a queued deployment row and launches the pipeline asynchronously.
func (d *Deployer) StartDeployment(site model.Site, triggerType string) (*model.Deployment, error) {
	lock := d.siteLock(site.ID)
	if !lock.TryLock() {
		return nil, errors.New("a deployment is already running for this site")
	}

	now := time.Now().UTC()
	releasePlaceholder := now.Format("20060102150405")
	logDir := filepath.Join(d.logsDir, "deployments", fmt.Sprintf("%d", site.ID))
	_ = os.MkdirAll(logDir, 0o750)

	res, err := d.db.Exec(`
		INSERT INTO deployments (site_id, release_name, trigger_type, status, started_at)
		VALUES (?, ?, ?, 'running', CURRENT_TIMESTAMP)
	`, site.ID, releasePlaceholder, triggerType)
	if err != nil {
		lock.Unlock()
		return nil, err
	}
	deployID, _ := res.LastInsertId()
	logPath := filepath.Join(logDir, fmt.Sprintf("%d.log", deployID))
	_, _ = d.db.Exec(`UPDATE deployments SET log_path = ? WHERE id = ?`, logPath, deployID)
	_, _ = d.db.Exec(`UPDATE sites SET status = 'deploying', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, site.ID)

	go func() {
		defer lock.Unlock()
		d.executeDeploy(site, deployID, logPath, now)
	}()

	return d.GetDeployment(deployID)
}

func (d *Deployer) executeDeploy(site model.Site, deployID int64, logPath string, startedAt time.Time) {
	logFile, _ := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	defer func() {
		if logFile != nil {
			_ = logFile.Close()
		}
	}()

	emit := func(line string) {
		ts := time.Now().UTC().Format("15:04:05")
		formatted := fmt.Sprintf("[%s] %s", ts, line)
		if logFile != nil {
			_, _ = fmt.Fprintln(logFile, formatted)
		}
		d.hub.Publish(deployID, formatted)
	}

	fail := func(err error) {
		dur := time.Since(startedAt).Milliseconds()
		emit("ERROR: " + err.Error())
		_, _ = d.db.Exec(`
			UPDATE deployments
			SET status='failed', error_message=?, finished_at=CURRENT_TIMESTAMP, duration_ms=?
			WHERE id=?
		`, err.Error(), dur, deployID)
		finalSiteStatus := "error"
		if site.CurrentRelease != "" {
			finalSiteStatus = "active"
		}
		_, _ = d.db.Exec(`UPDATE sites SET status=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, finalSiteStatus, site.ID)
		d.hub.Finish(deployID, "failed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	siteRoot := d.sysUser.SiteRoot(site.Slug)
	repoDir := filepath.Join(siteRoot, "repo.git")
	sshKeyPath := filepath.Join(siteRoot, "ssh", "id_ed25519")
	gitSSH := fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new", sshKeyPath)

	emit(fmt.Sprintf("Starting deployment #%d for %s (%s @ %s)", deployID, site.Name, site.Domain, site.Branch))

	// Step 1: Bare mirror clone / fetch
	if _, err := os.Stat(repoDir); os.IsNotExist(err) {
		emit("==> Cloning bare mirror from " + site.RepoURL)
		if err := d.runCmdStream(ctx, siteRoot, []string{"GIT_SSH_COMMAND=" + gitSSH}, emit, "git", "clone", "--mirror", site.RepoURL, repoDir); err != nil {
			fail(fmt.Errorf("git clone: %w", err))
			return
		}
	} else {
		emit("==> Fetching latest commits from " + site.RepoURL)
		if err := d.runCmdStream(ctx, repoDir, []string{"GIT_SSH_COMMAND=" + gitSSH}, emit, "git", "--git-dir="+repoDir, "fetch", "--prune", "origin"); err != nil {
			fail(fmt.Errorf("git fetch: %w", err))
			return
		}
	}

	// Resolve target commit metadata
	sha, msg, author, err := readCommitMeta(ctx, repoDir, site.Branch)
	if err != nil {
		fail(fmt.Errorf("resolve branch %q: %w", site.Branch, err))
		return
	}
	shortSHA := sha
	if len(shortSHA) > 7 {
		shortSHA = shortSHA[:7]
	}
	releaseName := fmt.Sprintf("%s-%s", startedAt.Format("20060102150405"), shortSHA)
	releaseDir := filepath.Join(siteRoot, "releases", releaseName)

	_, _ = d.db.Exec(`
		UPDATE deployments SET release_name=?, commit_sha=?, commit_message=?, commit_author=? WHERE id=?
	`, releaseName, sha, msg, author, deployID)

	emit(fmt.Sprintf("==> Checking out %s (%s) into releases/%s", shortSHA, msg, releaseName))
	if err := os.MkdirAll(releaseDir, 0o750); err != nil {
		fail(err)
		return
	}
	if err := extractGitArchive(ctx, repoDir, sha, releaseDir); err != nil {
		_ = os.RemoveAll(releaseDir)
		fail(fmt.Errorf("extract release: %w", err))
		return
	}

	// Step 2: Symlink shared/.env and shared/storage
	emit("==> Linking shared/.env and shared/storage")
	if err := linkSharedResources(siteRoot, releaseDir); err != nil {
		_ = os.RemoveAll(releaseDir)
		fail(err)
		return
	}
	if err := d.sysUser.ChownRelease(releaseDir, site.Slug); err != nil {
		fail(err)
		return
	}

	// Step 3: Composer install
	phpBin := model.PHPBinary(site.PHPVersion)
	if _, err := os.Stat(filepath.Join(releaseDir, "composer.json")); err == nil {
		emit(fmt.Sprintf("==> Running composer install with php%s --no-dev --prefer-dist --optimize-autoloader", model.NormalizePHPVersion(site.PHPVersion)))
		composerBin := "/usr/local/bin/composer"
		if _, err := os.Stat(composerBin); err != nil {
			if resolved, lerr := exec.LookPath("composer"); lerr == nil {
				composerBin = resolved
			}
		}
		if err := d.runAsSiteUser(ctx, site.Slug, releaseDir, nil, emit,
			phpBin, composerBin, "install", "--no-dev", "--prefer-dist", "--optimize-autoloader", "--no-interaction", "--no-progress"); err != nil {
			fail(fmt.Errorf("composer install: %w", err))
			return
		}
	}

	// Step 4: Optional Node.js asset build (capped at 1.5 GB heap to prevent OOM on 4 GB VPS)
	if site.NodeBuildEnabled {
		if _, err := os.Stat(filepath.Join(releaseDir, "package.json")); err == nil {
			installArgs := npmInstallArgs(releaseDir)
			emit(fmt.Sprintf("==> Running %s (NODE_OPTIONS=--max-old-space-size=1536)", strings.Join(installArgs[3:], " ")))
			buildEnv := []string{"NODE_OPTIONS=--max-old-space-size=1536"}
			if err := d.runAsSiteUser(ctx, site.Slug, releaseDir, buildEnv, emit,
				installArgs[0], installArgs[1:]...); err != nil {
				fail(fmt.Errorf("%s %s: %w", installArgs[3], installArgs[4], err))
				return
			}
			if err := d.runAsSiteUser(ctx, site.Slug, releaseDir, buildEnv, emit,
				"nice", "-n", "10", "npm", "run", "build"); err != nil {
				fail(fmt.Errorf("npm run build: %w", err))
				return
			}
			_ = os.RemoveAll(filepath.Join(releaseDir, "node_modules"))
		}
	}

	// Step 5: Laravel Artisan optimization & migrations
	if _, err := os.Stat(filepath.Join(releaseDir, "artisan")); err == nil {
		emit("==> Running php artisan storage:link")
		_ = d.runAsSiteUser(ctx, site.Slug, releaseDir, nil, emit, phpBin, "artisan", "storage:link", "--no-interaction")

		emit("==> Running php artisan config:cache, route:cache, view:cache")
		for _, sub := range []string{"config:cache", "route:cache", "view:cache"} {
			if err := d.runAsSiteUser(ctx, site.Slug, releaseDir, nil, emit, phpBin, "artisan", sub, "--no-interaction"); err != nil {
				fail(fmt.Errorf("artisan %s: %w", sub, err))
				return
			}
		}

		if site.RunMigrations {
			emit("==> Running php artisan migrate --force")
			if err := d.runAsSiteUser(ctx, site.Slug, releaseDir, nil, emit, phpBin, "artisan", "migrate", "--force", "--no-interaction"); err != nil {
				fail(fmt.Errorf("artisan migrate: %w", err))
				return
			}
		}
	}

	// Step 6: Ensure Caddy-readable public/ permissions & atomic symlink swap
	if err := d.sysUser.ChownRelease(releaseDir, site.Slug); err != nil {
		fail(err)
		return
	}
	if err := d.sysUser.ApplySitePermissions(site.Slug); err != nil {
		fail(err)
		return
	}
	emit("==> Swapping current symlink atomically to releases/" + releaseName)
	if err := AtomicSwapCurrent(siteRoot, releaseName); err != nil {
		fail(fmt.Errorf("atomic symlink swap: %w", err))
		return
	}

	// Step 7: Reload PHP-FPM (OPcache/realpath cache) & restart queue workers
	phpVer := model.NormalizePHPVersion(site.PHPVersion)
	emit(fmt.Sprintf("==> Reloading php%s-fpm & signaling queue:restart", phpVer))
	if err := d.fpm.Reload(ctx, phpVer); err != nil {
		emit(fmt.Sprintf("WARN: php%s-fpm reload: %s", phpVer, err.Error()))
	}
	if _, err := os.Stat(filepath.Join(siteRoot, "current", "artisan")); err == nil {
		_ = d.runAsSiteUser(ctx, site.Slug, filepath.Join(siteRoot, "current"), nil, emit, phpBin, "artisan", "queue:restart", "--no-interaction")
	}
	if site.NightwatchEnabled && !d.devMode {
		emit("==> Restarting Laravel Nightwatch agent (Supervisor)")
		_ = exec.CommandContext(ctx, "supervisorctl", "restart", "larapanel-nightwatch-"+site.Slug).Run()
	}

	// Step 8: Prune older releases
	keep := site.KeepReleases
	if keep < 1 {
		keep = 5
	}
	pruned := d.pruneReleases(site.ID, siteRoot, keep)
	if len(pruned) > 0 {
		emit(fmt.Sprintf("==> Pruned %d old release(s)", len(pruned)))
	}

	dur := time.Since(startedAt).Milliseconds()
	_, _ = d.db.Exec(`
		UPDATE deployments SET status='success', is_retained=1, finished_at=CURRENT_TIMESTAMP, duration_ms=? WHERE id=?
	`, dur, deployID)
	_, _ = d.db.Exec(`
		UPDATE sites SET current_release=?, status='active', updated_at=CURRENT_TIMESTAMP WHERE id=?
	`, releaseName, site.ID)

	emit(fmt.Sprintf("Deployment succeeded in %.2fs", float64(dur)/1000))
	d.hub.Finish(deployID, "success")
}

// Rollback atomically switches the current symlink back to an earlier retained release.
func (d *Deployer) Rollback(ctx context.Context, site model.Site, targetDeployID int64) (*model.Deployment, error) {
	lock := d.siteLock(site.ID)
	if !lock.TryLock() {
		return nil, errors.New("a deployment is already running for this site")
	}
	defer lock.Unlock()

	var targetRelease, targetSHA, targetMsg, targetAuthor string
	err := d.db.QueryRow(`
		SELECT release_name, commit_sha, commit_message, commit_author
		FROM deployments
		WHERE id = ? AND site_id = ? AND status = 'success' AND is_retained = 1
	`, targetDeployID, site.ID).Scan(&targetRelease, &targetSHA, &targetMsg, &targetAuthor)
	if err != nil {
		return nil, fmt.Errorf("rollback target not found or not retained: %w", err)
	}

	siteRoot := d.sysUser.SiteRoot(site.Slug)
	releasePath := filepath.Join(siteRoot, "releases", targetRelease)
	if _, err := os.Stat(releasePath); err != nil {
		_, _ = d.db.Exec(`UPDATE deployments SET is_retained = 0 WHERE id = ?`, targetDeployID)
		return nil, fmt.Errorf("release directory %s no longer exists on disk", releasePath)
	}

	start := time.Now().UTC()
	if err := AtomicSwapCurrent(siteRoot, targetRelease); err != nil {
		return nil, fmt.Errorf("atomic rollback swap: %w", err)
	}

	_ = d.fpm.Reload(ctx, site.PHPVersion)
	if _, err := os.Stat(filepath.Join(siteRoot, "current", "artisan")); err == nil {
		_ = d.runAsSiteUser(ctx, site.Slug, filepath.Join(siteRoot, "current"), nil, func(string) {}, model.PHPBinary(site.PHPVersion), "artisan", "queue:restart", "--no-interaction")
	}

	dur := time.Since(start).Milliseconds()
	res, err := d.db.Exec(`
		INSERT INTO deployments (site_id, release_name, commit_sha, commit_message, commit_author, trigger_type, status, is_retained, started_at, finished_at, duration_ms)
		VALUES (?, ?, ?, ?, ?, 'rollback', 'success', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, ?)
	`, site.ID, targetRelease, targetSHA, targetMsg, targetAuthor, dur)
	if err != nil {
		return nil, err
	}
	newID, _ := res.LastInsertId()
	_, _ = d.db.Exec(`UPDATE sites SET current_release = ?, status = 'active', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, targetRelease, site.ID)
	return d.GetDeployment(newID)
}

// ListDeployments returns recent deployments for a site.
func (d *Deployer) ListDeployments(siteID int64) ([]model.Deployment, error) {
	rows, err := d.db.Query(`
		SELECT id, site_id, release_name, commit_sha, commit_message, commit_author, trigger_type, status, is_retained, log_path, error_message, started_at, finished_at, duration_ms, created_at
		FROM deployments
		WHERE site_id = ?
		ORDER BY id DESC
		LIMIT 30
	`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.Deployment, 0)
	for rows.Next() {
		dep, err := scanDeployment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *dep)
	}
	return out, rows.Err()
}

// GetDeployment fetches a single deployment record by ID.
func (d *Deployer) GetDeployment(id int64) (*model.Deployment, error) {
	row := d.db.QueryRow(`
		SELECT id, site_id, release_name, commit_sha, commit_message, commit_author, trigger_type, status, is_retained, log_path, error_message, started_at, finished_at, duration_ms, created_at
		FROM deployments
		WHERE id = ?
	`, id)
	return scanDeployment(row)
}

// ReadDeploymentLog reads the persisted deployment log file from disk.
func (d *Deployer) ReadDeploymentLog(id int64) (string, error) {
	var logPath string
	if err := d.db.QueryRow(`SELECT log_path FROM deployments WHERE id = ?`, id).Scan(&logPath); err != nil {
		return "", err
	}
	if logPath == "" {
		return "", nil
	}
	raw, err := os.ReadFile(logPath)
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(raw), err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanDeployment(s scanner) (*model.Deployment, error) {
	var dep model.Deployment
	var retained int
	var started, finished sql.NullTime
	err := s.Scan(
		&dep.ID, &dep.SiteID, &dep.ReleaseName, &dep.CommitSHA, &dep.CommitMessage, &dep.CommitAuthor,
		&dep.TriggerType, &dep.Status, &retained, &dep.LogPath, &dep.ErrorMessage,
		&started, &finished, &dep.DurationMS, &dep.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	dep.IsRetained = retained == 1
	if started.Valid {
		t := started.Time
		dep.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		dep.FinishedAt = &t
	}
	return &dep, nil
}

// AtomicSwapCurrent updates `<siteRoot>/current` to point to `releases/<releaseName>` via POSIX rename(2).
func AtomicSwapCurrent(siteRoot, releaseName string) error {
	target := filepath.Join("releases", releaseName)
	tmpLink := filepath.Join(siteRoot, "current_tmp")
	finalLink := filepath.Join(siteRoot, "current")
	_ = os.Remove(tmpLink)
	if err := os.Symlink(target, tmpLink); err != nil {
		return err
	}
	return os.Rename(tmpLink, finalLink)
}

func npmInstallArgs(releaseDir string) []string {
	for _, lockfile := range []string{"package-lock.json", "npm-shrinkwrap.json"} {
		if _, err := os.Stat(filepath.Join(releaseDir, lockfile)); err == nil {
			return []string{"nice", "-n", "10", "npm", "ci", "--no-audit", "--no-fund"}
		}
	}
	return []string{"nice", "-n", "10", "npm", "install", "--no-audit", "--no-fund"}
}

func linkSharedResources(siteRoot, releaseDir string) error {
	envTarget := filepath.Join(siteRoot, "shared", ".env")
	envLink := filepath.Join(releaseDir, ".env")
	_ = os.Remove(envLink)
	if err := os.Symlink(envTarget, envLink); err != nil {
		return fmt.Errorf("symlink .env: %w", err)
	}

	storageTarget := filepath.Join(siteRoot, "shared", "storage")
	storageLink := filepath.Join(releaseDir, "storage")
	_ = os.RemoveAll(storageLink)
	if err := os.Symlink(storageTarget, storageLink); err != nil {
		return fmt.Errorf("symlink storage: %w", err)
	}
	return nil
}

func (d *Deployer) pruneReleases(siteID int64, siteRoot string, keep int) []string {
	releasesDir := filepath.Join(siteRoot, "releases")
	entries, err := os.ReadDir(releasesDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) <= keep {
		return nil
	}

	// Never prune the active current symlink target.
	currentTarget, _ := os.Readlink(filepath.Join(siteRoot, "current"))
	activeName := filepath.Base(currentTarget)

	var pruned []string
	for _, name := range names[keep:] {
		if name == activeName {
			continue
		}
		if os.RemoveAll(filepath.Join(releasesDir, name)) == nil {
			pruned = append(pruned, name)
			_, _ = d.db.Exec(`UPDATE deployments SET is_retained = 0 WHERE site_id = ? AND release_name = ?`, siteID, name)
		}
	}
	return pruned
}

func readCommitMeta(ctx context.Context, repoDir, branch string) (sha, msg, author string, err error) {
	ref := branch
	out, err := exec.CommandContext(ctx, "git", "--git-dir="+repoDir, "rev-parse", ref).Output()
	if err != nil {
		out, err = exec.CommandContext(ctx, "git", "--git-dir="+repoDir, "rev-parse", "refs/heads/"+branch).Output()
		if err != nil {
			return "", "", "", err
		}
	}
	sha = strings.TrimSpace(string(out))
	metaOut, err := exec.CommandContext(ctx, "git", "--git-dir="+repoDir, "log", "-1", "--pretty=format:%s%n%an", sha).Output()
	if err == nil {
		lines := strings.SplitN(strings.TrimSpace(string(metaOut)), "\n", 2)
		if len(lines) >= 1 {
			msg = lines[0]
		}
		if len(lines) >= 2 {
			author = lines[1]
		}
	}
	return sha, msg, author, nil
}

func extractGitArchive(ctx context.Context, repoDir, sha, destDir string) error {
	archiveCmd := exec.CommandContext(ctx, "git", "--git-dir="+repoDir, "archive", "--format=tar", sha)
	tarCmd := exec.CommandContext(ctx, "tar", "-xf", "-", "-C", destDir)

	pipe, err := archiveCmd.StdoutPipe()
	if err != nil {
		return err
	}
	tarCmd.Stdin = pipe
	var archiveErr, tarErr strings.Builder
	archiveCmd.Stderr = &archiveErr
	tarCmd.Stderr = &tarErr

	if err := archiveCmd.Start(); err != nil {
		return err
	}
	if err := tarCmd.Start(); err != nil {
		_ = archiveCmd.Process.Kill()
		return err
	}
	if err := archiveCmd.Wait(); err != nil {
		return fmt.Errorf("git archive: %w (%s)", err, archiveErr.String())
	}
	if err := tarCmd.Wait(); err != nil {
		return fmt.Errorf("tar extract: %w (%s)", err, tarErr.String())
	}
	return nil
}

func (d *Deployer) runCmdStream(ctx context.Context, dir string, extraEnv []string, emit func(string), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), extraEnv...)
	return streamCommand(cmd, emit)
}

func (d *Deployer) runAsSiteUser(ctx context.Context, slug, dir string, extraEnv []string, emit func(string), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), extraEnv...)
	if !d.devMode {
		uid, gid, err := d.sysUser.LookupUIDGID(slug)
		if err != nil {
			return err
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Credential: &syscall.Credential{Uid: uid, Gid: gid},
		}
		cmd.Env = append(cmd.Env, "HOME="+d.sysUser.SiteRoot(slug), "COMPOSER_HOME="+filepath.Join(d.sysUser.SiteRoot(slug), ".composer"))
	}
	return streamCommand(cmd, emit)
}

func streamCommand(cmd *exec.Cmd, emit func(string)) error {
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		return err
	}

	doneScan := make(chan struct{})
	go func() {
		defer close(doneScan)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			emit(sc.Text())
		}
	}()

	err := cmd.Wait()
	_ = pw.Close()
	<-doneScan
	_ = pr.Close()
	return err
}
