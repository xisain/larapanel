PATH := /home/deploy/.local/go/bin:/home/deploy/.local/node/bin:$(PATH)
export PATH

.PHONY: all build-web build test dev clean

all: build

build-web:
	cd web && npm ci && npm run build

build: build-web
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/larapanel ./cmd/larapanel

test:
	CGO_ENABLED=0 go test -v ./...

dev:
	LARAPANEL_DEV_MODE=true \
	LARAPANEL_LISTEN=127.0.0.1:8080 \
	LARAPANEL_DATA_DIR=/tmp/larapanel-dev/data \
	LARAPANEL_MASTER_KEY=/tmp/larapanel-dev/master.key \
	LARAPANEL_SITES_DIR=/tmp/larapanel-dev/sites \
	LARAPANEL_CADDY_CONFIG=/tmp/larapanel-dev/caddy.json \
	LARAPANEL_FPM_POOL_DIR=/tmp/larapanel-dev/fpm \
	LARAPANEL_SUPERVISOR_DIR=/tmp/larapanel-dev/supervisor \
	LARAPANEL_CRON_PATH=/tmp/larapanel-dev/cron \
	go run ./cmd/larapanel serve

clean:
	rm -rf bin web/dist
