# LaraPanel

Lightweight, low-memory self-hosted VPS deployment panel tailored for **Laravel** on a **2 vCPU / 4 GB RAM Ubuntu 24.04** server, running strictly behind **Cloudflare Tunnel (`cloudflared`)** with **PostgreSQL 16**, **Redis 7**, **Caddy v2**, **PHP 8.3-FPM**, and **Supervisor**.

## Key Features

- **Single Static Binary (~30 MB RAM)**: Go (`chi` + `coder/websocket` + `modernc.org/sqlite`) with embedded React + Vite + Tailwind UI via `embed.FS`.
- **Zero Exposed Web Ports**: UFW allows SSH only. Caddy binds to `127.0.0.1:80` (`automatic_https: off`) and LaraPanel binds to `127.0.0.1:8080`.
- **Zero-Downtime Git Deployments**: Bare mirror fetch with per-site Ed25519 deploy keys, `releases/`, `shared/.env`, `shared/storage`, `composer install --no-dev`, memory-capped `npm run build`, `artisan config:cache` + `migrate --force`, atomic `current` symlink swap, PHP-FPM reload, `queue:restart`, WebSocket live logs, and 1-click rollback.
- **Encrypted `.env` & Artisan Console**: AES-256-GCM encrypted `.env` storage + revision history, plus 1-click `migrate`, `optimize:clear`, `storage:link`, `queue:restart`, and maintenance mode (`artisan down` / `up`).
- **PostgreSQL 16 & Redis 7 Manager**: One-click database + owning role creation (avoiding PG15+ `public` schema permission errors) and `.env` credential injection.
- **Queue Workers & Scheduler**: Supervisor `queue:work` manager + `/etc/cron.d/larapanel-scheduler`.
- **Optional Cloudflare Zero Trust Access SSO**: Verifies `Cf-Access-Jwt-Assertion` headers against your Cloudflare team's JWKS.

## Build & Install on Ubuntu 24.04

```bash
make build
sudo CF_TUNNEL_TOKEN="<your-tunnel-token>" bash scripts/install.sh
```

## Cloudflare Zero Trust Tunnel Routes

| Public Hostname | Service Target | Access Policy |
| :--- | :--- | :--- |
| `panel.yourdomain.com` | `http://127.0.0.1:8080` | Cloudflare Access (your email) |
| `panel.yourdomain.com/api/webhooks/*` | `http://127.0.0.1:8080` | Bypass (HMAC-SHA256 verified) |
| `app.yourdomain.com` | `http://127.0.0.1:80` | Public or Cloudflare Access |
