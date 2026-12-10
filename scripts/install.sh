#!/usr/bin/env bash
set -euo pipefail

# LaraPanel Ubuntu 24.04 LTS Installer
# Tailored for 2 vCPU / 4 GB RAM VPS behind Cloudflare Tunnel (zero public HTTP/HTTPS ports).

if [[ "${EUID}" -ne 0 ]]; then
  echo "ERROR: Please run install.sh as root (sudo bash install.sh)." >&2
  exit 1
fi

ARCH="$(dpkg --print-architecture)"
REDIS_PASSWORD="${LARAPANEL_REDIS_PASSWORD:-$(openssl rand -hex 24)}"
CF_TUNNEL_TOKEN="${CF_TUNNEL_TOKEN:-}"
LARAPANEL_BIN_SRC="${LARAPANEL_BIN_SRC:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/bin/larapanel}"

echo "==> [1/9] Configuring 4 GB swap file & sysctl tuning..."
if ! swapon --show | grep -q '/swapfile'; then
  if [[ ! -f /swapfile ]]; then
    fallocate -l 4G /swapfile
    chmod 600 /swapfile
    mkswap /swapfile
  fi
  swapon /swapfile
  grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi
cat >/etc/sysctl.d/99-larapanel.conf <<'EOF'
vm.swappiness = 10
vm.vfs_cache_pressure = 50
EOF
sysctl --system >/dev/null

echo "==> [2/9] Capping systemd journal size..."
mkdir -p /etc/systemd/journald.conf.d
cat >/etc/systemd/journald.conf.d/99-larapanel.conf <<'EOF'
[Journal]
SystemMaxUse=100M
EOF
systemctl restart systemd-journald || true

echo "==> [3/9] Installing base packages, Multi-PHP (8.3–8.5) + Laravel extensions & Supervisor..."
export DEBIAN_FRONTEND=noninteractive
apt-get update -y
apt-get install -y --no-install-recommends \
  ca-certificates curl gnupg lsb-release git unzip tar openssl ufw \
  debian-keyring debian-archive-keyring apt-transport-https \
  software-properties-common supervisor cron acl

if ! ls /etc/apt/sources.list.d/*ondrej* >/dev/null 2>&1; then
  add-apt-repository -y ppa:ondrej/php
  apt-get update -y
fi

LARAPANEL_PHP_VERSIONS="${LARAPANEL_PHP_VERSIONS:-8.3 8.4 8.5}"
for PHP_VER in ${LARAPANEL_PHP_VERSIONS}; do
  echo "  -> Installing PHP ${PHP_VER}-FPM & extensions..."
  if apt-get install -y --no-install-recommends \
    "php${PHP_VER}-fpm" "php${PHP_VER}-cli" "php${PHP_VER}-common" \
    "php${PHP_VER}-pgsql" "php${PHP_VER}-mysql" "php${PHP_VER}-sqlite3" \
    "php${PHP_VER}-mbstring" "php${PHP_VER}-xml" "php${PHP_VER}-curl" \
    "php${PHP_VER}-zip" "php${PHP_VER}-bcmath" "php${PHP_VER}-intl" "php${PHP_VER}-gd"; then
    apt-get install -y --no-install-recommends "php${PHP_VER}-redis" || true
    if [[ "${PHP_VER}" != "8.5" ]]; then
      apt-get install -y --no-install-recommends "php${PHP_VER}-opcache" || true
    fi
    mkdir -p "/etc/php/${PHP_VER}/fpm/conf.d"
    cat >"/etc/php/${PHP_VER}/fpm/conf.d/99-larapanel.ini" <<'EOF'
opcache.enable=1
opcache.memory_consumption=128
opcache.interned_strings_buffer=16
opcache.max_accelerated_files=10000
opcache.revalidate_freq=2
realpath_cache_size=4096K
realpath_cache_ttl=600
expose_php=Off
EOF
    systemctl enable --now "php${PHP_VER}-fpm"
  else
    echo "WARN: PHP ${PHP_VER} packages not available in apt yet, skipping."
  fi
done

echo "==> [4/9] Installing Composer & Node.js 22 LTS..."
if [[ ! -x /usr/local/bin/composer ]]; then
  EXPECTED_SIG="$(curl -fsSL https://composer.github.io/installer.sig)"
  php -r "copy('https://getcomposer.org/installer', '/tmp/composer-setup.php');"
  ACTUAL_SIG="$(php -r "echo hash_file('sha384', '/tmp/composer-setup.php');")"
  if [[ "${EXPECTED_SIG}" != "${ACTUAL_SIG}" ]]; then
    echo "ERROR: Invalid Composer installer checksum" >&2
    rm -f /tmp/composer-setup.php
    exit 1
  fi
  php /tmp/composer-setup.php --install-dir=/usr/local/bin --filename=composer
  rm -f /tmp/composer-setup.php
fi

if ! command -v node >/dev/null 2>&1 || [[ "$(node -v | cut -d. -f1 | tr -d v)" -lt 22 ]]; then
  curl -fsSL https://deb.nodesource.com/setup_22.x | bash -
  apt-get install -y nodejs
fi

echo "==> [5/9] Installing Caddy v2 (loopback 127.0.0.1:80, Admin 127.0.0.1:2019)..."
if ! command -v caddy >/dev/null 2>&1; then
  curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/gpg.key | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
  curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt | tee /etc/apt/sources.list.d/caddy-stable.list >/dev/null
  apt-get update -y
  apt-get install -y caddy
fi
mkdir -p /etc/caddy /etc/systemd/system/caddy.service.d
if [[ ! -f /etc/caddy/caddy.json ]]; then
  cat >/etc/caddy/caddy.json <<'EOF'
{
  "admin": { "listen": "127.0.0.1:2019" },
  "apps": {
    "http": {
      "servers": {
        "srv_tunnel": {
          "listen": ["127.0.0.1:80"],
          "automatic_https": { "disable": true },
          "trusted_proxies": { "source": "static", "ranges": ["127.0.0.1/32", "::1/128"] },
          "routes": []
        }
      }
    }
  }
}
EOF
fi
cat >/etc/systemd/system/caddy.service.d/override.conf <<'EOF'
[Service]
ExecStart=
ExecStart=/usr/bin/caddy run --environ --resume --config /etc/caddy/caddy.json
ExecReload=
ExecReload=/usr/bin/caddy reload --config /etc/caddy/caddy.json --force
EOF
systemctl disable --now nginx apache2 2>/dev/null || true
systemctl daemon-reload
systemctl enable --now caddy

echo "==> [6/9] Installing & tuning PostgreSQL 16..."
apt-get install -y postgresql postgresql-contrib
PG_CONF_DIR="/etc/postgresql/16/main/conf.d"
mkdir -p "${PG_CONF_DIR}"
cat >"${PG_CONF_DIR}/99-larapanel.conf" <<'EOF'
listen_addresses = '127.0.0.1'
port = 5432
max_connections = 60
shared_buffers = 512MB
effective_cache_size = 1536MB
work_mem = 8MB
maintenance_work_mem = 128MB
wal_buffers = 16MB
checkpoint_completion_target = 0.9
random_page_cost = 1.1
effective_io_concurrency = 200
EOF
systemctl enable --now postgresql
systemctl restart postgresql

# Provision local larapanel superuser/createrole role on 127.0.0.1
PG_PASS="$(openssl rand -hex 24)"
if ! su - postgres -c "psql -tAc \"SELECT 1 FROM pg_roles WHERE rolname='larapanel'\"" | grep -q 1; then
  su - postgres -c "psql -c \"CREATE ROLE larapanel WITH LOGIN SUPERUSER CREATEDB CREATEROLE PASSWORD '${PG_PASS}';\""
else
  su - postgres -c "psql -c \"ALTER ROLE larapanel WITH PASSWORD '${PG_PASS}';\""
fi

echo "==> [7/9] Installing & tuning Redis 7 (256MB, noeviction)..."
apt-get install -y redis-server
cat >/etc/redis/redis-larapanel.conf <<EOF
bind 127.0.0.1 ::1
port 6379
maxmemory 256mb
maxmemory-policy noeviction
requirepass ${REDIS_PASSWORD}
EOF
grep -q 'include /etc/redis/redis-larapanel.conf' /etc/redis/redis.conf || echo 'include /etc/redis/redis-larapanel.conf' >> /etc/redis/redis.conf
systemctl enable --now redis-server
systemctl restart redis-server
systemctl enable --now supervisor

echo "==> [8/9] Installing cloudflared & configuring SSH-only UFW firewall..."
if ! command -v cloudflared >/dev/null 2>&1; then
  curl -fsSL "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${ARCH}.deb" -o /tmp/cloudflared.deb
  dpkg -i /tmp/cloudflared.deb
  rm -f /tmp/cloudflared.deb
fi
if [[ -n "${CF_TUNNEL_TOKEN}" ]]; then
  cloudflared service install "${CF_TUNNEL_TOKEN}" || true
  systemctl enable --now cloudflared || true
fi

ufw --force default deny incoming
ufw --force default allow outgoing
ufw limit OpenSSH
ufw --force enable

echo "==> [9/9] Installing LaraPanel binary, master key & systemd service..."
mkdir -p /etc/larapanel /var/lib/larapanel/logs /var/www/sites
if [[ ! -f /etc/larapanel/master.key ]]; then
  openssl rand -hex 32 >/etc/larapanel/master.key
  chmod 600 /etc/larapanel/master.key
fi

cat >/etc/larapanel/env <<EOF
LARAPANEL_LISTEN=127.0.0.1:8080
LARAPANEL_DATA_DIR=/var/lib/larapanel
LARAPANEL_MASTER_KEY=/etc/larapanel/master.key
LARAPANEL_SITES_DIR=/var/www/sites
LARAPANEL_CADDY_ADMIN=http://127.0.0.1:2019
LARAPANEL_CADDY_CONFIG=/etc/caddy/caddy.json
LARAPANEL_PG_DSN=postgres://larapanel:${PG_PASS}@127.0.0.1:5432/postgres?sslmode=disable
LARAPANEL_REDIS_ADDR=127.0.0.1:6379
LARAPANEL_REDIS_PASSWORD=${REDIS_PASSWORD}
LARAPANEL_SECURE_COOKIE=true
EOF
chmod 600 /etc/larapanel/env

if [[ -f "${LARAPANEL_BIN_SRC}" ]]; then
  install -m 0755 "${LARAPANEL_BIN_SRC}" /usr/local/bin/larapanel
else
  echo "WARN: ${LARAPANEL_BIN_SRC} not found; build with 'make build' and copy bin/larapanel to /usr/local/bin/larapanel."
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ -f "${SCRIPT_DIR}/larapanel.service" ]]; then
  install -m 0644 "${SCRIPT_DIR}/larapanel.service" /etc/systemd/system/larapanel.service
  systemctl daemon-reload
  if [[ -x /usr/local/bin/larapanel ]]; then
    systemctl enable --now larapanel
  fi
fi

echo ""
echo "=================================================================="
echo " LaraPanel installation complete!"
echo " - Panel Listen:   http://127.0.0.1:8080 (Cloudflare Tunnel only)"
echo " - Caddy Ingress:  http://127.0.0.1:80   (Cloudflare Tunnel only)"
echo " - Public Ports:   SSH only (UFW denies 80, 443, 5432, 6379, 8080)"
echo " - Next step:      In Cloudflare Zero Trust Tunnel:"
echo "     1. panel.yourdomain.com -> http://127.0.0.1:8080 (+ CF Access)"
echo "     2. *.yourdomain.com     -> http://127.0.0.1:80"
echo "=================================================================="
