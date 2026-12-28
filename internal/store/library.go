package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// Library is the stored result of the last successful scan.
type Library struct {
	Profiles []QualityProfile
	Tags     []Tag
	Movies   []Movie
	Files    []MovieFile
	History  []HistoryEvent // oldest first
	// Exceptions may include expired ones, made for a file since replaced.
	Exceptions []Exception
}

// LoadLibrary reads everything from one consistent state of the database.
func (s *Store) LoadLibrary(ctx context.Context) (Library, error) {
	var lib Library
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return lib, fmt.Errorf("lecture de la bibliothèque : %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	lib.Profiles, err = queryAll(ctx, tx, `SELECT id, name, upgrade_allowed, cutoff, min_format_score,
		cutoff_format_score, language, items FROM quality_profiles ORDER BY id`,
		func(scan scanFunc) (p QualityProfile, err error) {
			var items string
			err = scan(&p.ID, &p.Name, &p.UpgradeAllowed, &p.Cutoff, &p.MinFormatScore,
				&p.CutoffFormatScore, &p.Language, &items)
			return p, decode(err, field{items, &p.Items})
		})
	if err != nil {
		return lib, fmt.Errorf("lecture des profils : %w", err)
	}

	lib.Tags, err = queryAll(ctx, tx, "SELECT id, label FROM tags ORDER BY id",
		func(scan scanFunc) (t Tag, err error) { return t, scan(&t.ID, &t.Label) })
	if err != nil {
		return lib, fmt.Errorf("lecture des tags : %w", err)
	}

	lib.Movies, err = queryAll(ctx, tx, `SELECT id, title, original_title, sort_title, original_language, year,
		runtime_minutes, quality_profile_id, monitored, title_slug, tmdb_id, tags, added_at,
		genres, root_folder FROM movies ORDER BY id`,
		func(scan scanFunc) (m Movie, err error) {
			var tags, added, genres string
			err = scan(&m.ID, &m.Title, &m.OriginalTitle, &m.SortTitle, &m.OriginalLanguage, &m.Year,
				&m.RuntimeMinutes, &m.QualityProfileID, &m.Monitored, &m.TitleSlug, &m.TmdbID, &tags, &added,
				&genres, &m.RootFolder)
			if err = decode(err, field{tags, &m.Tags}, field{genres, &m.Genres}); err == nil {
				m.AddedAt, err = parseTime(added)
			}
			return m, err
		})
	if err != nil {
		return lib, fmt.Errorf("lecture des films : %w", err)
	}

	lib.Files, err = queryAll(ctx, tx, `SELECT id, movie_id, relative_path, size_bytes, added_at, scene_name,
		release_group, edition, languages, quality, custom_formats, custom_format_score,
		quality_cutoff_not_met, media_info FROM movie_files ORDER BY movie_id`,
		func(scan scanFunc) (f MovieFile, err error) {
			var added, languages, quality, formats string
			var mediaInfo sql.NullString
			err = scan(&f.ID, &f.MovieID, &f.RelativePath, &f.SizeBytes, &added, &f.SceneName, &f.ReleaseGroup,
				&f.Edition, &languages, &quality, &formats, &f.CustomFormatScore, &f.QualityCutoffNotMet, &mediaInfo)
			fields := []field{{languages, &f.Languages}, {quality, &f.Quality}, {formats, &f.CustomFormats}}
			if mediaInfo.Valid {
				fields = append(fields, field{mediaInfo.String, &f.MediaInfo})
			}
			if err = decode(err, fields...); err == nil {
				f.AddedAt, err = parseTime(added)
			}
			return f, err
		})
	if err != nil {
		return lib, fmt.Errorf("lecture des fichiers : %w", err)
	}

	lib.History, err = queryAll(ctx, tx, `SELECT id, movie_id, event_type, date, source_title, download_id,
		quality, languages, data FROM history ORDER BY date, id`,
		func(scan scanFunc) (e HistoryEvent, err error) {
			var date, quality, languages, data string
			err = scan(&e.ID, &e.MovieID, &e.EventType, &date, &e.SourceTitle, &e.DownloadID,
				&quality, &languages, &data)
			if err = decode(err, field{quality, &e.Quality}, field{languages, &e.Languages}, field{data, &e.Data}); err == nil {
				e.Date, err = parseTime(date)
			}
			return e, err
		})
	if err != nil {
		return lib, fmt.Errorf("lecture de l'historique : %w", err)
	}

	lib.Exceptions, err = queryAll(ctx, tx, "SELECT movie_id, movie_file_id, rule FROM exceptions ORDER BY movie_id, rule",
		func(scan scanFunc) (e Exception, err error) { return e, scan(&e.MovieID, &e.MovieFileID, &e.Rule) })
	if err != nil {
		return lib, fmt.Errorf("lecture des exceptions : %w", err)
	}
	return lib, nil
}

type scanFunc func(dest ...any) error

// field is a JSON column and where to decode it.
type field struct {
	raw  string
	dest any
}

func decode(err error, fields ...field) error {
	for _, f := range fields {
		if err != nil {
			return err
		}
		err = json.Unmarshal([]byte(f.raw), f.dest)
	}
	return err
}

func queryAll[T any](ctx context.Context, tx *sql.Tx, query string, read func(scanFunc) (T, error)) ([]T, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		row, err := read(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
