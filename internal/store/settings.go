package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// LoadSettings returns the saved JSON document, or "" if there is none.
func (s *Store) LoadSettings(ctx context.Context) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings").Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("lecture des réglages : %w", err)
	}
	return value, nil
}

// SaveSettings replaces the JSON document.
func (s *Store) SaveSettings(ctx context.Context, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (id, value) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET value = excluded.value`, value)
	if err != nil {
		return fmt.Errorf("enregistrement des réglages : %w", err)
	}
	return nil
}

// SaveException accepts a file as it is, for one rule or for all of them.
func (s *Store) SaveException(ctx context.Context, e Exception) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO exceptions (movie_id, rule, movie_file_id, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (movie_id, rule) DO UPDATE SET movie_file_id = excluded.movie_file_id, created_at = excluded.created_at`,
		e.MovieID, e.Rule, e.MovieFileID, formatTime(time.Now()))
	if err != nil {
		return fmt.Errorf("enregistrement de l'exception : %w", err)
	}
	return nil
}

// DeleteException does nothing if there is none.
func (s *Store) DeleteException(ctx context.Context, movieID int, rule string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM exceptions WHERE movie_id = ? AND rule = ?", movieID, rule); err != nil {
		return fmt.Errorf("suppression de l'exception : %w", err)
	}
	return nil
}
