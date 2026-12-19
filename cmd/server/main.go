package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"link-anime/internal/api"
	"link-anime/internal/auth"
	"link-anime/internal/config"
	"link-anime/internal/database"
	"link-anime/internal/monitor"
	"link-anime/internal/notify"
	"link-anime/internal/recovery"
	"link-anime/internal/rss"
	"link-anime/internal/scanner"
	"link-anime/internal/ws"
)

//go:embed all:dist
var frontendFS embed.FS

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	// Load config from env vars
	cfg := config.Load()

	// Initialize database
	backups := recovery.New(cfg.BackupDir, cfg.Version)
	beforeMigration := func(schema int) error {
		err := backups.BeforeMigration(schema)
		if err != nil {
			// The activity table may not exist yet. Leave the old database
			// untouched, and alert through the configured notification channel.
			url, _ := database.GetSetting("notify_url")
			if url == "" {
				url = cfg.NotifyURL
			}
			notify.New(url).Send("link-anime upgrade stopped", "Could not verify the pre-upgrade backup. Check storage and the container logs.", nil, "red")
		}
		return err
	}
	if err := database.InitWithBackup(cfg.DataDir, beforeMigration); err != nil {
		log.Fatalf("Database init failed: %v", err)
	}
	defer database.Close()
	if err := backups.Init(); err != nil {
		log.Fatalf("Backup setup failed: %v", err)
	}

	// Initialize password
	if err := auth.InitPassword(cfg.Password); err != nil {
		log.Fatalf("Password init failed: %v", err)
	}

	// Start session cleanup
	auth.CleanupExpiredSessions()

	// Initialize video extension matcher
	scanner.InitVideoExtensions(cfg.VideoExtensions)

	// Create WebSocket hub
	hub := ws.NewHub()

	// Create API server (clients initialized as nil, ReinitClients populates them)
	server := &api.Server{
		Config:   cfg,
		Hub:      hub,
		Recovery: backups,
	}

	// Initialize integration clients from DB settings (first) or env vars (fallback).
	// This ensures credentials saved via the Settings UI survive container restarts.
	server.ReinitClients()
	stopOperations := server.StartOperations()
	stopBackups := server.StartBackups()
	defer stopBackups()
	defer stopOperations()

	// Helper to prefer DB settings over config defaults
	settingOr := func(key, fallback string) string {
		if v, err := database.GetSetting(key); err == nil && v != "" {
			return v
		}
		return fallback
	}

	// Create RSS poller (getter func reads server.Qbit so reinitClients updates are reflected)
	poller := rss.NewPoller(hub, server.Qbit.Load, 15*time.Minute)
	poller.Background = server.Maintenance.RLocker()
	poller.MediaDir = func() string { return settingOr("media_dir", cfg.MediaDir) }
	poller.MoviesDir = func() string { return settingOr("movies_dir", cfg.MoviesDir) }
	poller.Category = func() string { return settingOr("qbit_category", cfg.QbitCategory) }
	server.Poller = poller

	// Create download monitor (polls qBit every 5s, broadcasts progress via WS)
	dlMonitor := monitor.NewDownloadMonitor(
		hub,
		server.Qbit.Load,
		server.Notifier.Load,
		func() string {
			// Prefer DB setting over config
			if v, err := database.GetSetting("qbit_category"); err == nil && v != "" {
				return v
			}
			return cfg.QbitCategory
		},
		5*time.Second,
	)
	dlMonitor.Background = server.Maintenance.RLocker()
	autoLinker := &rss.AutoLinker{
		BeforeBatch: server.BeforeBatch,
		BeforeLink:  server.BeforeAutoLink,
		OnLinked:    server.Linked,
		Hub:         hub,
		Notifier:    server.Notifier.Load,
		DownloadDir: func() string { return settingOr("download_dir", cfg.DownloadDir) },
		MediaDir:    func() string { return settingOr("media_dir", cfg.MediaDir) },
		MoviesDir:   func() string { return settingOr("movies_dir", cfg.MoviesDir) },
		ShokoScan:   server.ScheduleShokoImport,
	}
	poller.Link = autoLinker.Link
	dlMonitor.OnSnapshot = poller.Reconcile
	dlMonitor.OnComplete = server.Completed
	poller.Start()
	defer poller.Stop()
	dlMonitor.Start()
	defer dlMonitor.Stop()

	// Embed frontend static files
	var staticFS http.FileSystem
	dist, err := fs.Sub(frontendFS, "dist")
	if err != nil {
		log.Printf("Warning: frontend not embedded, running API-only: %v", err)
	} else {
		staticFS = http.FS(dist)
	}

	// Create router
	router := api.NewRouter(server, staticFS)

	// Start HTTP server
	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Printf("link-anime starting on %s", addr)
	log.Printf("  Download dir: %s", cfg.DownloadDir)
	log.Printf("  Media dir:    %s", cfg.MediaDir)
	log.Printf("  Movies dir:   %s", cfg.MoviesDir)

	httpServer := &http.Server{
		Addr:    addr,
		Handler: router,
	}

	// Drain in-flight requests before stopping workers and closing SQLite.
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		signal.Stop(sigCh)
		log.Println("Shutting down...")
		if err := httpServer.Shutdown(context.Background()); err != nil {
			log.Printf("HTTP shutdown: %v", err)
		}
	}()

	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Server error: %v", err)
	}
	<-drained
}
