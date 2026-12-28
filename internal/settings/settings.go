// Package settings holds what the user can change from the interface.
package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"radarr-audit/internal/audit"
	"radarr-audit/internal/store"
)

const (
	defaultBulkDelay = 30
	minBulkDelay     = 5 // indexers ban clients that search too fast
	maxBulkDelay     = 3600
)

// Values is stored and exchanged as JSON.
type Values struct {
	Audit audit.Settings `json:"audit"`
	// BulkDelaySeconds is the pause between two searches of a grouped action.
	BulkDelaySeconds int `json:"bulkDelaySeconds"`
}

func Defaults() Values {
	return Values{Audit: audit.DefaultSettings(), BulkDelaySeconds: defaultBulkDelay}
}

// Validate returns an error the user can understand.
func (v Values) Validate() error {
	if v.BulkDelaySeconds < minBulkDelay || v.BulkDelaySeconds > maxBulkDelay {
		return fmt.Errorf("le délai entre deux recherches doit être compris entre %d et %d secondes", minBulkDelay, maxBulkDelay)
	}
	return v.Audit.Validate()
}

// Manager keeps the values in memory and in the database.
type Manager struct {
	store   *store.Store
	mu      sync.Mutex
	current Values
}

// Open reads the saved values. Unusable ones are ignored rather than preventing
// the application from starting.
func Open(ctx context.Context, st *store.Store, log *slog.Logger) (*Manager, error) {
	m := &Manager{store: st, current: Defaults()}
	raw, err := st.LoadSettings(ctx)
	if err != nil || raw == "" {
		return m, err
	}
	saved := Defaults() // gives a value to what an older version did not save
	if err := json.Unmarshal([]byte(raw), &saved); err == nil {
		err = saved.Validate()
		if err == nil {
			m.current = saved
			return m, nil
		}
		log.Warn("réglages enregistrés invalides, valeurs par défaut utilisées", "erreur", err)
		return m, nil
	}
	log.Warn("réglages enregistrés illisibles, valeurs par défaut utilisées")
	return m, nil
}

// Current must not be modified.
func (m *Manager) Current() Values {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

// BulkDelay is the pause between two searches of a grouped action.
func (m *Manager) BulkDelay() time.Duration {
	return time.Duration(m.Current().BulkDelaySeconds) * time.Second
}

// Save expects validated values.
func (m *Manager) Save(ctx context.Context, v Values) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.store.SaveSettings(ctx, string(raw)); err != nil {
		return err
	}
	m.current = v
	return nil
}
