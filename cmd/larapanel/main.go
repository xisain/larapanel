package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"larapanel/internal/api"
	"larapanel/internal/auth"
	"larapanel/internal/caddy"
	"larapanel/internal/config"
	"larapanel/internal/crypto"
	"larapanel/internal/db"
	"larapanel/internal/deploy"
	"larapanel/internal/fpm"
	"larapanel/internal/monitor"
	"larapanel/internal/services"
	"larapanel/internal/sysuser"
	"larapanel/web"
)

var version = "0.1.0"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println("larapanel", version)
			return
		case "init-admin":
			runInitAdmin(os.Args[2:])
			return
		case "serve":
			os.Args = append(os.Args[:1], os.Args[2:]...)
		}
	}

	listenFlag := flag.String("listen", "", "Override LARAPANEL_LISTEN address")
	flag.Parse()

	cfg := config.Load()
	if *listenFlag != "" {
		cfg.ListenAddr = *listenFlag
	}

	srv, cleanup, err := buildServer(cfg)
	if err != nil {
		log.Fatalf("init larapanel: %v", err)
	}
	defer cleanup()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go srv.StartMonitorLoop(ctx)
	if !cfg.DevMode {
		srv.ReconcileRuntime(ctx)
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("LaraPanel v%s listening on http://%s (dev_mode=%v)", version, cfg.ListenAddr, cfg.DevMode)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down LaraPanel...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
}

func runInitAdmin(args []string) {
	fs := flag.NewFlagSet("init-admin", flag.ExitOnError)
	email := fs.String("email", "", "Admin email")
	password := fs.String("password", "", "Admin password")
	_ = fs.Parse(args)
	if *email == "" || len(*password) < 8 {
		log.Fatal("usage: larapanel init-admin -email admin@example.com -password <min-8-chars>")
	}
	cfg := config.Load()
	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	authSvc := auth.NewService(conn, cfg.SecureCookie)
	if err := authSvc.EnsureAdminExists(*email, *password); err != nil {
		log.Fatalf("ensure admin: %v", err)
	}
	fmt.Printf("Admin user %s configured.\n", *email)
}

func buildServer(cfg *config.Config) (*api.Server, func(), error) {
	key, err := crypto.LoadOrGenerateMasterKey(cfg.MasterKeyPath)
	if err != nil {
		return nil, nil, err
	}
	cipher, err := crypto.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		return nil, nil, err
	}

	sysUserMgr := sysuser.NewManager(cfg.SitesDir, cfg.DevMode)
	fpmMgr := fpm.NewManager(cfg.PHPBaseDir, cfg.FPMPoolDir, cfg.SitesDir, cfg.DevMode)
	caddyClient := caddy.NewClient(cfg.CaddyAdminURL, cfg.CaddyConfigPath, cfg.SitesDir, cfg.DevMode)
	logHub := deploy.NewLogHub()

	srv := api.NewServer(api.Deps{
		Config:     cfg,
		DB:         conn,
		Cipher:     cipher,
		Auth:       auth.NewService(conn, cfg.SecureCookie),
		CFVerifier: auth.NewCFAccessVerifier(cfg.CFAccessTeam, cfg.CFAccessAUD),
		Caddy:      caddyClient,
		FPM:        fpmMgr,
		SysUser:    sysUserMgr,
		Env:        services.NewEnvService(conn, cipher, sysUserMgr),
		Artisan:    services.NewArtisanService(sysUserMgr, cfg.DevMode),
		Postgres:   services.NewPostgresService(conn, cipher, cfg.PostgresDSN, cfg.BackupsDir, cfg.DevMode),
		MariaDB:    services.NewMariaDBService(conn, cipher, cfg.MariaDBDSN, cfg.BackupsDir, cfg.DevMode),
		Redis:      services.NewRedisService(cfg.RedisAddr, cfg.RedisPassword, cfg.DevMode),
		Supervisor: services.NewSupervisorService(conn, cfg.SupervisorDir, sysUserMgr, cfg.SitesDir, cfg.DevMode),
		Cron:       services.NewCronService(conn, cfg.CronFilePath, cfg.SitesDir, sysUserMgr),
		PHP:        services.NewPHPService(conn, cfg.PHPBaseDir, cfg.DevMode),
		Logs:       services.NewLogService(sysUserMgr),
		Storage:    services.NewStorageService(sysUserMgr),
		Deployer:   deploy.NewDeployer(conn, cfg.LogsDir, sysUserMgr, fpmMgr, logHub, cfg.DevMode),
		LogHub:     logHub,
		Monitor:    monitor.NewCollector(cfg.DevMode),
		SPAHandler: web.SPAHandler(),
	})

	return srv, func() { _ = conn.Close() }, nil
}
