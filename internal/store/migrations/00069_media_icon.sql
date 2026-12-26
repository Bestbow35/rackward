-- A custom media app's own icon (decision 0138): a bundled icon's name, or 'upload' with the image in media_icon.
-- Not in home_icon: restoring a saved version of Home replaces that table.

-- +goose Up
ALTER TABLE media_source ADD COLUMN icon TEXT NOT NULL DEFAULT '';
CREATE TABLE media_icon (
    app  TEXT PRIMARY KEY REFERENCES media_source (name) ON DELETE CASCADE,
    data BLOB NOT NULL,
    type TEXT NOT NULL,
    hash TEXT NOT NULL
);

-- +goose Down
DROP TABLE media_icon;
ALTER TABLE media_source DROP COLUMN icon;
