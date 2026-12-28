// Package config reads and validates the environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"
)

// minScanInterval prevents a typo such as "24s" from hammering Radarr.
const minScanInterval = 5 * time.Minute

// Secret is a string that never prints its value.
type Secret string

func (Secret) String() string       { return "[masqué]" }
func (Secret) GoString() string     { return "[masqué]" }
func (Secret) LogValue() slog.Value { return slog.StringValue("[masqué]") }

// Reveal returns the actual value.
func (s Secret) Reveal() string { return string(s) }

// Config is the validated application configuration.
type Config struct {
	RadarrURL       *url.URL
	RadarrPublicURL *url.URL
	RadarrAPIKey    Secret
	ListenAddr      string
	DataDir         string
	AuthUser        string
	AuthPassword    Secret
	ScanInterval    time.Duration // 0 means manual scans only
	LogLevel        slog.Level
}

// AuthEnabled reports whether basic auth is configured.
func (c Config) AuthEnabled() bool { return c.AuthUser != "" }

// Load reads the configuration through getenv (os.Getenv in production).
// Every problem is reported at once.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	get := func(name, def string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		return def
	}

	cfg := Config{
		ListenAddr: get("LISTEN_ADDR", ":8080"),
		DataDir:    get("DATA_DIR", "/data"),
		AuthUser:   get("AUTH_USER", ""),
		// Not trimmed: spaces may be part of a password.
		AuthPassword: Secret(getenv("AUTH_PASSWORD")),
	}

	var err error
	if cfg.RadarrURL, err = parseURL("RADARR_URL", get("RADARR_URL", "")); err != nil {
		errs = append(errs, err)
	}
	cfg.RadarrPublicURL = cfg.RadarrURL
	if public := get("RADARR_PUBLIC_URL", ""); public != "" {
		if cfg.RadarrPublicURL, err = parseURL("RADARR_PUBLIC_URL", public); err != nil {
			errs = append(errs, err)
		}
	}
	if cfg.RadarrAPIKey, err = loadAPIKey(get("RADARR_API_KEY", ""), get("RADARR_API_KEY_FILE", "")); err != nil {
		errs = append(errs, err)
	}
	if (cfg.AuthUser == "") != (cfg.AuthPassword == "") {
		errs = append(errs, errors.New("AUTH_USER et AUTH_PASSWORD doivent être définis ensemble"))
	}
	if raw := get("SCAN_INTERVAL", ""); raw != "" {
		cfg.ScanInterval, err = time.ParseDuration(raw)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("SCAN_INTERVAL invalide (ex. 24h) : %w", err))
		case cfg.ScanInterval < minScanInterval:
			errs = append(errs, fmt.Errorf("SCAN_INTERVAL doit valoir au moins %s", minScanInterval))
		}
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(get("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL invalide (debug, info, warn, error) : %w", err))
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

func parseURL(name, raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("%s est obligatoire", name)
	}
	// The raw value and the parse error are left out: they may hold a password.
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%s doit être une URL http(s) complète, ex. http://radarr:7878", name)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%s ne doit contenir ni identifiants, ni paramètres, ni fragment", name)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}

func loadAPIKey(value, file string) (Secret, error) {
	switch {
	case value != "" && file != "":
		return "", errors.New("définir RADARR_API_KEY ou RADARR_API_KEY_FILE, pas les deux")
	case value != "":
		return Secret(value), nil
	case file == "":
		return "", errors.New("RADARR_API_KEY (ou RADARR_API_KEY_FILE) est obligatoire")
	}
	content, err := os.ReadFile(file) // #nosec G304 -- path chosen by the administrator
	if err != nil {
		return "", fmt.Errorf("lecture de RADARR_API_KEY_FILE : %w", err)
	}
	key := strings.TrimSpace(string(content))
	if key == "" {
		return "", errors.New("RADARR_API_KEY_FILE est vide")
	}
	return Secret(key), nil
}
