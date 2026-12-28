-- Data used by the library filters only. It is empty until the next scan.
ALTER TABLE movies ADD COLUMN genres TEXT NOT NULL DEFAULT '[]'; -- JSON array of names
ALTER TABLE movies ADD COLUMN root_folder TEXT NOT NULL DEFAULT '';

CREATE TABLE tags (
    id    INTEGER PRIMARY KEY,
    label TEXT NOT NULL
);
