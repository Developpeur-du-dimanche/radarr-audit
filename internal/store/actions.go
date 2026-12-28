package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

const actionColumns = `id, movie_id, movie_title, kind, state, message, created_at, updated_at, release, quality,
	size_bytes, indexer, download_id, command_id, progress, last_history_id, before_file, after_file`

// CreateAction records an action before it is sent to Radarr. It fails if the
// movie already has an active one.
func (s *Store) CreateAction(ctx context.Context, a *Action) error {
	before, err := marshalSummary(a.Before)
	if err != nil {
		return err
	}
	a.CreatedAt = time.Now().UTC().Truncate(time.Millisecond)
	a.UpdatedAt = a.CreatedAt
	res, err := s.db.ExecContext(ctx, `INSERT INTO actions (movie_id, movie_title, kind, state, message, created_at,
		updated_at, release, quality, size_bytes, indexer, download_id, command_id, progress, last_history_id,
		before_file, final) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.MovieID, a.MovieTitle, a.Kind, a.State, a.Message, formatTime(a.CreatedAt), formatTime(a.UpdatedAt), a.Release,
		a.Quality, a.SizeBytes, a.Indexer, a.DownloadID, a.CommandID, a.Progress, a.LastHistoryID, before, a.State.Final())
	if err != nil {
		return fmt.Errorf("journalisation de l'action : %w", err)
	}
	a.ID, err = res.LastInsertId()
	return err
}

// UpdateAction saves everything that can change during the life of an action.
func (s *Store) UpdateAction(ctx context.Context, a *Action) error {
	after, err := marshalSummary(a.After)
	if err != nil {
		return err
	}
	a.UpdatedAt = time.Now().UTC().Truncate(time.Millisecond)
	_, err = s.db.ExecContext(ctx, `UPDATE actions SET state = ?, message = ?, updated_at = ?, release = ?, quality = ?,
		size_bytes = ?, indexer = ?, download_id = ?, command_id = ?, progress = ?, after_file = ?, final = ? WHERE id = ?`,
		a.State, a.Message, formatTime(a.UpdatedAt), a.Release, a.Quality, a.SizeBytes, a.Indexer, a.DownloadID, a.CommandID,
		a.Progress, after, a.State.Final(), a.ID)
	if err != nil {
		return fmt.Errorf("mise à jour de l'action %d : %w", a.ID, err)
	}
	return nil
}

// ActiveActions returns the unfinished actions, oldest first.
func (s *Store) ActiveActions(ctx context.Context) ([]Action, error) {
	return s.actions(ctx, "SELECT "+actionColumns+" FROM actions WHERE final = 0 ORDER BY id")
}

// RecentActions returns the last actions, newest first.
func (s *Store) RecentActions(ctx context.Context, limit int) ([]Action, error) {
	return s.actions(ctx, "SELECT "+actionColumns+" FROM actions ORDER BY id DESC LIMIT ?", limit)
}

// LastAction returns the newest action of a movie, or nil.
func (s *Store) LastAction(ctx context.Context, movieID int) (*Action, error) {
	list, err := s.actions(ctx, "SELECT "+actionColumns+" FROM actions WHERE movie_id = ? ORDER BY id DESC LIMIT 1", movieID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) actions(ctx context.Context, query string, args ...any) ([]Action, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("lecture des actions : %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Action
	for rows.Next() {
		var a Action
		var created, updated string
		var before, after sql.NullString
		err := rows.Scan(&a.ID, &a.MovieID, &a.MovieTitle, &a.Kind, &a.State, &a.Message, &created, &updated, &a.Release,
			&a.Quality, &a.SizeBytes, &a.Indexer, &a.DownloadID, &a.CommandID, &a.Progress, &a.LastHistoryID, &before, &after)
		if before.Valid {
			err = decode(err, field{before.String, &a.Before})
		}
		if after.Valid {
			err = decode(err, field{after.String, &a.After})
		}
		if err == nil {
			a.CreatedAt, err = parseTime(created)
		}
		if err == nil {
			a.UpdatedAt, err = parseTime(updated)
		}
		if err != nil {
			return nil, fmt.Errorf("lecture des actions : %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func marshalSummary(f *FileSummary) (any, error) {
	if f == nil {
		return nil, nil
	}
	raw, err := json.Marshal(f)
	return string(raw), err
}
