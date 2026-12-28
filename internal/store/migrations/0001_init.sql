-- Mirror of the Radarr data needed by the audit. Everything here except
-- "scans" is replaced by a successful scan.
-- Dates are UTC text in a fixed-width format, so they sort as strings.

CREATE TABLE quality_profiles (
    id                  INTEGER PRIMARY KEY,
    name                TEXT    NOT NULL,
    upgrade_allowed     INTEGER NOT NULL,
    cutoff              INTEGER NOT NULL,
    min_format_score    INTEGER NOT NULL,
    cutoff_format_score INTEGER NOT NULL,
    language            TEXT    NOT NULL,
    items               TEXT    NOT NULL -- JSON, in Radarr order (worst first)
);

CREATE TABLE movies (
    id                 INTEGER PRIMARY KEY,
    title              TEXT    NOT NULL,
    original_title     TEXT    NOT NULL,
    sort_title         TEXT    NOT NULL,
    original_language  TEXT    NOT NULL,
    year               INTEGER NOT NULL,
    runtime_minutes    INTEGER NOT NULL, -- 0 = unknown
    quality_profile_id INTEGER NOT NULL,
    monitored          INTEGER NOT NULL,
    title_slug         TEXT    NOT NULL,
    tmdb_id            INTEGER NOT NULL,
    tags               TEXT    NOT NULL, -- JSON array of Radarr tag ids
    added_at           TEXT    NOT NULL
);

-- A movie without a row here has no file.
CREATE TABLE movie_files (
    id                     INTEGER PRIMARY KEY,
    movie_id               INTEGER NOT NULL UNIQUE REFERENCES movies (id) ON DELETE CASCADE,
    relative_path          TEXT    NOT NULL,
    size_bytes             INTEGER NOT NULL,
    added_at               TEXT    NOT NULL,
    scene_name             TEXT    NOT NULL,
    release_group          TEXT    NOT NULL,
    edition                TEXT    NOT NULL,
    languages              TEXT    NOT NULL, -- JSON array of names
    quality                TEXT    NOT NULL, -- JSON
    custom_formats         TEXT    NOT NULL, -- JSON array of names
    custom_format_score    INTEGER,          -- NULL = not provided
    quality_cutoff_not_met INTEGER NOT NULL,
    media_info             TEXT              -- JSON, NULL = never analysed by Radarr
);

-- No foreign key: history is upserted incrementally, then pruned.
CREATE TABLE history (
    id           INTEGER PRIMARY KEY,
    movie_id     INTEGER NOT NULL,
    event_type   TEXT    NOT NULL,
    date         TEXT    NOT NULL,
    source_title TEXT    NOT NULL,
    download_id  TEXT    NOT NULL,
    quality      TEXT    NOT NULL, -- JSON
    languages    TEXT    NOT NULL, -- JSON array of names
    data         TEXT    NOT NULL  -- JSON, allow-listed keys only
);
CREATE INDEX history_movie_date ON history (movie_id, date);
CREATE INDEX history_date ON history (date);

CREATE TABLE scans (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    status         TEXT    NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    started_at     TEXT    NOT NULL,
    finished_at    TEXT,
    error          TEXT    NOT NULL DEFAULT '',
    -- The columns below are only meaningful for a successful scan.
    source         TEXT    NOT NULL DEFAULT '', -- Radarr URL, detects a change of instance
    radarr_version TEXT    NOT NULL DEFAULT '',
    history_mode   TEXT    NOT NULL DEFAULT '', -- full | incremental
    history_complete INTEGER NOT NULL DEFAULT 0,
    movies         INTEGER NOT NULL DEFAULT 0,
    movie_files    INTEGER NOT NULL DEFAULT 0,
    history_events INTEGER NOT NULL DEFAULT 0
);
