-- Media libraries and NAS storage (decision 0046).

-- +goose Up

-- A NAS's datasets, shares and volumes with their sizes (model.StorageArea as
-- JSON), rewritten by SaveCycle.
CREATE TABLE storage_area (
    key    TEXT PRIMARY KEY, -- <source>|<name>
    source TEXT NOT NULL,
    data   TEXT NOT NULL CHECK (json_valid(data))
);

-- What a media app holds (store.MediaLibrary as JSON): Sonarr's series,
-- Radarr's movies, Plex's libraries. Read less often than the pipeline, so a
-- round that didn't read it leaves it. error / tried_at: the last attempt.
CREATE TABLE media_library (
    app      TEXT PRIMARY KEY,
    data     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(data)),
    error    TEXT NOT NULL DEFAULT '',
    tried_at TEXT NOT NULL DEFAULT ''
);

-- qBittorrent's torrents by state, from the latest round ('' for other apps).
ALTER TABLE media_app ADD COLUMN torrents TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE media_app DROP COLUMN torrents;
DROP TABLE media_library;
DROP TABLE storage_area;
