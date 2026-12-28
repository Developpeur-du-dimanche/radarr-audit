// Command radarr-audit audits a Radarr library.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"radarr-audit/internal/api"
	"radarr-audit/internal/config"
	"radarr-audit/internal/download"
	"radarr-audit/internal/radarr"
	"radarr-audit/internal/scan"
	"radarr-audit/internal/settings"
	"radarr-audit/internal/store"
	"radarr-audit/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(os.Getenv("LISTEN_ADDR")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "radarr-audit :", err)
		os.Exit(1)
	}
}

// healthcheck lets Docker test the container, whose image has no shell nor curl.
func healthcheck(listenAddr string) error {
	host, port, err := net.SplitHostPort(cmp.Or(strings.TrimSpace(listenAddr), ":8080"))
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil) // #nosec G704 -- own address, set by the administrator
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- same
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz a répondu %d", res.StatusCode)
	}
	return nil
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
	prefs, err := settings.Open(ctx, st, log)
	if err != nil {
		return err
	}
	analyzer := scan.NewAnalyzer(st, prefs.Current().Audit)
	downloads := download.New(client, st, analyzer, scanner, log)
	defer downloads.Close()

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("écoute sur %s : %w", cfg.ListenAddr, err)
	}
	srv := &http.Server{
		Handler: api.New(api.Options{Store: st, Scanner: scanner, Log: log, Web: web.Files(), Done: ctx.Done(),
			Analyzer: analyzer, Downloads: downloads, Settings: prefs, RadarrPublicURL: cfg.RadarrPublicURL,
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
