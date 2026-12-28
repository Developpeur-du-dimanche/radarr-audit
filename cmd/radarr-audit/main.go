// Command radarr-audit audits a Radarr library.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"radarr-audit/internal/api"
	"radarr-audit/internal/audit"
	"radarr-audit/internal/config"
	"radarr-audit/internal/download"
	"radarr-audit/internal/radarr"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/store"
	"radarr-audit/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "radarr-audit :", err)
		os.Exit(1)
	}
}

func run() (err error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("configuration invalide :\n%w", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, st.Close()) }()
	if err := st.FailInterruptedScans(ctx, time.Now()); err != nil {
		return err
	}

	client := radarr.New(cfg.RadarrURL, cfg.RadarrAPIKey.Reveal())
	scanner := scan.New(client, st, cfg.RadarrURL.String(), log)
	defer scanner.Close() // runs before st.Close
	analyzer := scan.NewAnalyzer(st, audit.DefaultSettings())
	downloads := download.New(client, st, analyzer, scanner, log)
	defer downloads.Close()

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("écoute sur %s : %w", cfg.ListenAddr, err)
	}
	srv := &http.Server{
		Handler: api.New(api.Options{Store: st, Scanner: scanner, Log: log, Web: web.Files(), Done: ctx.Done(),
			Analyzer: analyzer, Downloads: downloads, RadarrPublicURL: cfg.RadarrPublicURL,
			AuthUser: cfg.AuthUser, AuthPassword: cfg.AuthPassword.Reveal()}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if !cfg.AuthEnabled() {
		log.Warn("aucune authentification : toute personne ayant accès à cette adresse peut lancer des téléchargements, définir AUTH_USER et AUTH_PASSWORD")
	}
	log.Info("démarrage", "adresse", listener.Addr().String(), "radarr", cfg.RadarrURL.String())

	if cfg.ScanInterval > 0 {
		log.Info("scans planifiés", "intervalle", cfg.ScanInterval)
		go scanner.RunEvery(ctx, cfg.ScanInterval)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(listener) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serveur HTTP : %w", err)
	case <-ctx.Done():
	}
	stop() // a second Ctrl+C kills the process
	log.Info("arrêt en cours")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
