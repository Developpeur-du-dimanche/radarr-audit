package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"RADARR_URL": "http://radarr:7878/radarr/", "RADARR_API_KEY": "k"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RadarrURL.String() != "http://radarr:7878/radarr" || cfg.RadarrPublicURL.String() != "http://radarr:7878/radarr" {
		t.Errorf("urls = %s, %s", cfg.RadarrURL, cfg.RadarrPublicURL)
	}
	if cfg.ListenAddr != ":8080" || cfg.DataDir != "/data" || cfg.ScanInterval != 0 || cfg.LogLevel != slog.LevelInfo || cfg.AuthEnabled() {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadAPIKeyFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(env(map[string]string{"RADARR_URL": "http://r", "RADARR_API_KEY_FILE": file, "SCAN_INTERVAL": "24h"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RadarrAPIKey.Reveal() != "from-file" || cfg.ScanInterval != 24*time.Hour {
		t.Errorf("key or interval not loaded")
	}
}

func TestLoadErrors(t *testing.T) {
	tests := map[string]struct {
		override map[string]string
		want     string
	}{
		"missing url":     {map[string]string{"RADARR_URL": ""}, "RADARR_URL est obligatoire"},
		"no scheme":       {map[string]string{"RADARR_URL": "radarr:7878"}, "URL http(s)"},
		"credentials":     {map[string]string{"RADARR_URL": "http://u:hunter2@r"}, "identifiants"},
		"missing key":     {map[string]string{"RADARR_API_KEY": ""}, "RADARR_API_KEY"},
		"both keys":       {map[string]string{"RADARR_API_KEY_FILE": "x"}, "pas les deux"},
		"half auth":       {map[string]string{"AUTH_USER": "me"}, "ensemble"},
		"bad interval":    {map[string]string{"SCAN_INTERVAL": "daily"}, "SCAN_INTERVAL"},
		"short interval":  {map[string]string{"SCAN_INTERVAL": "24s"}, "au moins"},
		"negative period": {map[string]string{"SCAN_INTERVAL": "-1h"}, "au moins"},
		"bad level":       {map[string]string{"LOG_LEVEL": "loud"}, "LOG_LEVEL"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			values := map[string]string{"RADARR_URL": "http://r", "RADARR_API_KEY": "k"}
			for k, v := range tt.override {
				values[k] = v
			}
			_, err := Load(env(values))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Error("error leaks the password")
			}
		})
	}
}

func TestSecretIsNeverPrinted(t *testing.T) {
	cfg := Config{RadarrAPIKey: "topsecret", AuthPassword: "topsecret"}
	var logs strings.Builder
	slog.New(slog.NewTextHandler(&logs, nil)).Info("x", "key", cfg.RadarrAPIKey, "cfg", cfg)
	out := fmt.Sprintf("%v %+v %#v %s", cfg, cfg, cfg, cfg.RadarrAPIKey) + logs.String()
	if strings.Contains(out, "topsecret") {
		t.Errorf("secret leaked: %s", out)
	}
}
