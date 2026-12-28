-- Newest event read by the scan. See Store.HistoryCursor.
ALTER TABLE scans ADD COLUMN history_cursor TEXT;
UPDATE scans SET history_cursor = (SELECT max(date) FROM history)
WHERE id = (SELECT max(id) FROM scans WHERE status = 'succeeded');

-- Journal of the downloads requested from the application. Never pruned by a
-- scan. No secret here: neither guid nor URL.
CREATE TABLE actions (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    movie_id        INTEGER NOT NULL,
    movie_title     TEXT    NOT NULL,
    kind            TEXT    NOT NULL,
    state           TEXT    NOT NULL,
    message         TEXT    NOT NULL,
    created_at      TEXT    NOT NULL,
    updated_at      TEXT    NOT NULL,
    release         TEXT    NOT NULL,
    quality         TEXT    NOT NULL,
    size_bytes      INTEGER NOT NULL,
    indexer         TEXT    NOT NULL,
    download_id     TEXT    NOT NULL,
    command_id      INTEGER NOT NULL,
    progress        REAL    NOT NULL,
    last_history_id INTEGER NOT NULL,
    before_file     TEXT, -- JSON, NULL = no file
    after_file      TEXT, -- JSON, NULL = not imported
    final           INTEGER NOT NULL
);
-- At most one active action per movie: the last guard against a double grab.
CREATE UNIQUE INDEX actions_active ON actions (movie_id) WHERE final = 0;
