package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// BeginScan records a new running scan and returns its id.
func (s *Store) BeginScan(ctx context.Context, startedAt time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO scans (status, started_at) VALUES (?, ?)", ScanRunning, formatTime(startedAt))
	if err != nil {
		return 0, fmt.Errorf("création du scan : %w", err)
	}
	return res.LastInsertId()
}

// FailScan closes a scan without touching the previous results.
func (s *Store) FailScan(ctx context.Context, id int64, finishedAt time.Time, reason string) error {
	_, err := s.db.ExecContext(ctx,
		"UPDATE scans SET status = ?, finished_at = ?, error = ? WHERE id = ?",
		ScanFailed, formatTime(finishedAt), reason, id)
	if err != nil {
		return fmt.Errorf("clôture du scan %d : %w", id, err)
	}
	return nil
}

// FailInterruptedScans closes the scans left running by a crash. It must be
// called at startup, before any scan.
func (s *Store) FailInterruptedScans(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		"UPDATE scans SET status = ?, finished_at = ?, error = ? WHERE status = ?",
		ScanFailed, formatTime(now), "interrompu par l'arrêt de l'application", ScanRunning)
	if err != nil {
		return fmt.Errorf("clôture des scans interrompus : %w", err)
	}
	return nil
}

// LastScan returns the most recent scan with the given status,
// or nil.
func (s *Store) LastScan(ctx context.Context, status ScanStatus) (*Scan, error) {
	var (
		scan     = Scan{Status: status}
		started  string
		finished sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, started_at, finished_at, error, radarr_version, history_mode, movies, movie_files, history_events
		FROM scans WHERE status = ? ORDER BY id DESC LIMIT 1`, status).
		Scan(&scan.ID, &started, &finished, &scan.Error, &scan.RadarrVersion, &scan.HistoryMode,
			&scan.Movies, &scan.MovieFiles, &scan.HistoryEvents)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lecture du dernier scan : %w", err)
	}
	if scan.StartedAt, err = parseTime(started); err != nil {
		return nil, err
	}
	if finished.Valid {
		t, err := parseTime(finished.String)
		if err != nil {
			return nil, err
		}
		scan.FinishedAt = &t
	}
	return &scan, nil
}

// HistoryCursor returns the date of the newest event the last scan had read. It
// returns the zero time when the full history must be read: no successful scan
// yet, other Radarr instance, incomplete or empty history.
//
// The date comes from Radarr, so a clock difference has no effect. It is frozen
// by the scan: ReplaceMovie stores newer events, but of one movie only.
func (s *Store) HistoryCursor(ctx context.Context, source string) (time.Time, error) {
	var cursor sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT history_cursor
		FROM (SELECT source, history_complete, history_cursor FROM scans WHERE status = ? ORDER BY id DESC LIMIT 1)
		WHERE source = ? AND history_complete = 1`, ScanSucceeded, source).Scan(&cursor)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !cursor.Valid) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("lecture du curseur d'historique : %w", err)
	}
	return parseTime(cursor.String)
}

// CompleteScan replaces the stored library with snap and marks the scan as
// successful, all in one transaction.
func (s *Store) CompleteScan(ctx context.Context, id int64, finishedAt time.Time, snap Snapshot) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, table := range []string{"movie_files", "movies", "quality_profiles", "tags"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil { // #nosec G202 -- constant names
				return err
			}
		}
		if snap.HistoryMode == HistoryFull {
			if _, err := tx.ExecContext(ctx, "DELETE FROM history"); err != nil {
				return err
			}
		}
		if err := insertSnapshot(ctx, tx, snap); err != nil {
			return err
		}
		// Removing a movie from Radarr removes its history too.
		if _, err := tx.ExecContext(ctx, "DELETE FROM history WHERE movie_id NOT IN (SELECT id FROM movies)"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE scans SET status = ?, finished_at = ?, source = ?, radarr_version = ?, history_mode = ?,
				history_complete = ?, movies = ?, movie_files = ?, history_events = (SELECT count(*) FROM history),
				history_cursor = (SELECT max(date) FROM history)
			WHERE id = ?`,
			ScanSucceeded, formatTime(finishedAt), snap.Source, snap.RadarrVersion, snap.HistoryMode,
			snap.HistoryComplete, len(snap.Movies), len(snap.Files), id)
		return err
	})
	if err != nil {
		return fmt.Errorf("enregistrement du scan %d : %w", id, err)
	}
	return nil
}

// ReplaceMovie updates one movie between two scans, after an import. A nil file
// means it has none.
func (s *Store) ReplaceMovie(ctx context.Context, movie Movie, file *MovieFile, events []HistoryEvent) error {
	snap := Snapshot{Movies: []Movie{movie}, History: events}
	if file != nil {
		snap.Files = []MovieFile{*file}
	}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		// The file goes with it (ON DELETE CASCADE).
		if _, err := tx.ExecContext(ctx, "DELETE FROM movies WHERE id = ?", movie.ID); err != nil {
			return err
		}
		return insertSnapshot(ctx, tx, snap)
	})
	if err != nil {
		return fmt.Errorf("mise à jour du film %d : %w", movie.ID, err)
	}
	return nil
}

func insertSnapshot(ctx context.Context, tx *sql.Tx, snap Snapshot) error {
	err := insertAll(ctx, tx, `INSERT INTO quality_profiles
		(id, name, upgrade_allowed, cutoff, min_format_score, cutoff_format_score, language, items)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, snap.Profiles, func(p QualityProfile) []any {
		return []any{p.ID, p.Name, p.UpgradeAllowed, p.Cutoff, p.MinFormatScore, p.CutoffFormatScore,
			p.Language, jsonValue{p.Items}}
	})
	if err != nil {
		return fmt.Errorf("profils : %w", err)
	}
	err = insertAll(ctx, tx, "INSERT INTO tags (id, label) VALUES (?, ?)", snap.Tags,
		func(t Tag) []any { return []any{t.ID, t.Label} })
	if err != nil {
		return fmt.Errorf("tags : %w", err)
	}
	err = insertAll(ctx, tx, `INSERT INTO movies
		(id, title, original_title, sort_title, original_language, year, runtime_minutes,
		 quality_profile_id, monitored, title_slug, tmdb_id, tags, added_at, genres, root_folder)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, snap.Movies, func(m Movie) []any {
		return []any{m.ID, m.Title, m.OriginalTitle, m.SortTitle, m.OriginalLanguage, m.Year, m.RuntimeMinutes,
			m.QualityProfileID, m.Monitored, m.TitleSlug, m.TmdbID, jsonValue{m.Tags}, formatTime(m.AddedAt),
			jsonValue{m.Genres}, m.RootFolder}
	})
	if err != nil {
		return fmt.Errorf("films : %w", err)
	}
	err = insertAll(ctx, tx, `INSERT INTO movie_files
		(id, movie_id, relative_path, size_bytes, added_at, scene_name, release_group, edition, languages,
		 quality, custom_formats, custom_format_score, quality_cutoff_not_met, media_info)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, snap.Files, func(f MovieFile) []any {
		var mediaInfo any
		if f.MediaInfo != nil {
			mediaInfo = jsonValue{f.MediaInfo}
		}
		return []any{f.ID, f.MovieID, f.RelativePath, f.SizeBytes, formatTime(f.AddedAt), f.SceneName,
			f.ReleaseGroup, f.Edition, jsonValue{f.Languages}, jsonValue{f.Quality}, jsonValue{f.CustomFormats},
			f.CustomFormatScore, f.QualityCutoffNotMet, mediaInfo}
	})
	if err != nil {
		return fmt.Errorf("fichiers : %w", err)
	}
	err = insertAll(ctx, tx, `INSERT OR REPLACE INTO history
		(id, movie_id, event_type, date, source_title, download_id, quality, languages, data)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, snap.History, func(e HistoryEvent) []any {
		return []any{e.ID, e.MovieID, e.EventType, formatTime(e.Date), e.SourceTitle, e.DownloadID,
			jsonValue{e.Quality}, jsonValue{e.Languages}, jsonValue{e.Data}}
	})
	if err != nil {
		return fmt.Errorf("historique : %w", err)
	}
	return nil
}

// jsonValue marks a column stored as JSON text.
type jsonValue struct{ v any }

func insertAll[T any](ctx context.Context, tx *sql.Tx, query string, rows []T, args func(T) []any) (err error) {
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, stmt.Close()) }()
	for _, row := range rows {
		values := args(row)
		for i, value := range values {
			if j, ok := value.(jsonValue); ok {
				raw, err := json.Marshal(j.v)
				if err != nil {
					return err
				}
				values[i] = string(raw)
			}
		}
		if _, err := stmt.ExecContext(ctx, values...); err != nil {
			return err
		}
	}
	return nil
}
