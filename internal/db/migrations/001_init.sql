-- Initial LaraPanel SQLite schema (PostgreSQL 16 + Cloudflare Tunnel edition)

CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sessions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    user_agent  TEXT NOT NULL DEFAULT '',
    ip_address  TEXT NOT NULL DEFAULT '',
    expires_at  DATETIME NOT NULL,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS settings (
    key          TEXT PRIMARY KEY,
    value        TEXT NOT NULL,
    is_encrypted INTEGER NOT NULL DEFAULT 0,
    updated_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sites (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    slug                TEXT NOT NULL UNIQUE,
    domain              TEXT NOT NULL UNIQUE,
    aliases_json        TEXT NOT NULL DEFAULT '[]',
    force_https         INTEGER NOT NULL DEFAULT 1,

    repo_url            TEXT NOT NULL,
    branch              TEXT NOT NULL DEFAULT 'main',
    deploy_key_pub      TEXT NOT NULL DEFAULT '',
    deploy_key_priv_enc TEXT NOT NULL DEFAULT '',
    webhook_secret_enc  TEXT NOT NULL DEFAULT '',
    auto_deploy         INTEGER NOT NULL DEFAULT 0,

    php_version         TEXT NOT NULL DEFAULT '8.3',
    fpm_max_children    INTEGER NOT NULL DEFAULT 6,
    fpm_memory_limit_mb INTEGER NOT NULL DEFAULT 128,
    node_build_enabled  INTEGER NOT NULL DEFAULT 1,
    node_build_command  TEXT NOT NULL DEFAULT 'npm ci && npm run build',
    run_migrations      INTEGER NOT NULL DEFAULT 1,
    keep_releases       INTEGER NOT NULL DEFAULT 5,

    current_release     TEXT NOT NULL DEFAULT '',
    maintenance_mode    INTEGER NOT NULL DEFAULT 0,
    maintenance_secret  TEXT NOT NULL DEFAULT '',
    scheduler_enabled   INTEGER NOT NULL DEFAULT 0,
    redis_db_index      INTEGER NOT NULL DEFAULT 0,
    status              TEXT NOT NULL DEFAULT 'provisioning',

    created_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at          DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS site_envs (
    site_id     INTEGER PRIMARY KEY REFERENCES sites(id) ON DELETE CASCADE,
    content_enc TEXT NOT NULL,
    sha256_hash TEXT NOT NULL,
    version     INTEGER NOT NULL DEFAULT 1,
    updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS site_env_revisions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    site_id     INTEGER NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    content_enc TEXT NOT NULL,
    created_by  INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_env_revisions_site ON site_env_revisions(site_id, version DESC);

CREATE TABLE IF NOT EXISTS deployments (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    site_id        INTEGER NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    release_name   TEXT NOT NULL,
    commit_sha     TEXT NOT NULL DEFAULT '',
    commit_message TEXT NOT NULL DEFAULT '',
    commit_author  TEXT NOT NULL DEFAULT '',
    trigger_type   TEXT NOT NULL,
    status         TEXT NOT NULL,
    is_retained    INTEGER NOT NULL DEFAULT 1,
    log_path       TEXT NOT NULL DEFAULT '',
    error_message  TEXT NOT NULL DEFAULT '',
    started_at     DATETIME,
    finished_at    DATETIME,
    duration_ms    INTEGER NOT NULL DEFAULT 0,
    created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_deployments_site_created ON deployments(site_id, created_at DESC);

CREATE TABLE IF NOT EXISTS databases (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    site_id         INTEGER REFERENCES sites(id) ON DELETE SET NULL,
    db_name         TEXT NOT NULL UNIQUE,
    db_user         TEXT NOT NULL UNIQUE,
    db_password_enc TEXT NOT NULL,
    encoding        TEXT NOT NULL DEFAULT 'UTF8',
    extensions_json TEXT NOT NULL DEFAULT '[]',
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS queue_workers (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    site_id         INTEGER NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    connection      TEXT NOT NULL DEFAULT 'redis',
    queue           TEXT NOT NULL DEFAULT 'default',
    numprocs        INTEGER NOT NULL DEFAULT 1,
    tries           INTEGER NOT NULL DEFAULT 3,
    timeout         INTEGER NOT NULL DEFAULT 90,
    sleep           INTEGER NOT NULL DEFAULT 3,
    max_time        INTEGER NOT NULL DEFAULT 3600,
    memory_limit_mb INTEGER NOT NULL DEFAULT 128,
    stopwaitsecs    INTEGER NOT NULL DEFAULT 60,
    auto_start      INTEGER NOT NULL DEFAULT 1,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(site_id, name)
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id       INTEGER REFERENCES users(id) ON DELETE SET NULL,
    action        TEXT NOT NULL,
    target_type   TEXT NOT NULL,
    target_id     TEXT NOT NULL DEFAULT '',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    ip_address    TEXT NOT NULL DEFAULT '',
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);
