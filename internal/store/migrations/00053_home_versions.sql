-- Home's version history (decision 0105): a copy of Home's own tables before each YAML apply, Homepage import,
-- layout preset and "Arrange Home", the last 20 kept.

-- +goose Up

-- data: JSON of every row of home_tile, home_widget (keys still sealed: they open only under the widget's own
-- id, which a restore keeps), home_group, home_bookmark, home_info and home_icon, and the page settings
-- (ui_setting home_look). A value stored as bytes (an uploaded icon) is kept once in home_version_blob by its
-- SHA-256 and named in data by that hash. Never sent out of the server: the API gives only time, cause and changes.
CREATE TABLE home_version (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    cause      TEXT NOT NULL CHECK (cause IN ('yaml', 'import', 'preset', 'arrange', 'restore')),
    data       TEXT NOT NULL
);

CREATE TABLE home_version_blob (
    sha  TEXT PRIMARY KEY,
    data BLOB NOT NULL
);

-- +goose Down
DROP TABLE home_version_blob;
DROP TABLE home_version;
