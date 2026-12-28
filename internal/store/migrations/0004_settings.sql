-- User choices. Never touched by a scan.
CREATE TABLE settings (
    id    INTEGER PRIMARY KEY CHECK (id = 1),
    value TEXT NOT NULL -- JSON
);

-- "I accept it as it is". An exception only applies to the file it was made
-- for: it expires when movie_file_id is no longer the file of the movie.
CREATE TABLE exceptions (
    movie_id      INTEGER NOT NULL,
    rule          TEXT    NOT NULL, -- '' = the whole movie
    movie_file_id INTEGER NOT NULL,
    created_at    TEXT    NOT NULL,
    PRIMARY KEY (movie_id, rule)
);
