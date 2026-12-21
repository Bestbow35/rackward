-- Layouts per screen (decision 0109): named layouts beside the main one. The main layout stays in home_tile,
-- home_group and the home_look setting, unchanged; another layout holds its own page settings, groups, and each
-- card's group, order, width, hidden and pinned. Names, icons, colours, links, widgets and keys stay shared.

-- +goose Up

CREATE TABLE home_layout (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    slug      TEXT    NOT NULL UNIQUE,
    name      TEXT    NOT NULL UNIQUE,
    position  INTEGER NOT NULL DEFAULT 0,
    new_cards TEXT    NOT NULL DEFAULT 'show' CHECK (new_cards IN ('show', 'hide')),
    look      TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE home_layout_group (
    layout_id   INTEGER NOT NULL REFERENCES home_layout (id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    position    INTEGER NOT NULL DEFAULT 0,
    columns     INTEGER NOT NULL DEFAULT 0,
    collapsed   INTEGER NOT NULL DEFAULT 0,
    own         INTEGER NOT NULL DEFAULT 0,
    style       TEXT    NOT NULL DEFAULT '',
    icon        TEXT    NOT NULL DEFAULT '',
    tab         TEXT    NOT NULL DEFAULT '',
    hide_header INTEGER NOT NULL DEFAULT 0,
    parent      TEXT    NOT NULL DEFAULT '',
    width       INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (layout_id, name)
);

CREATE TABLE home_layout_tile (
    layout_id INTEGER NOT NULL REFERENCES home_layout (id) ON DELETE CASCADE,
    tile_key  TEXT    NOT NULL,
    category  TEXT    NOT NULL DEFAULT '',
    position  INTEGER NOT NULL DEFAULT 0,
    span      INTEGER NOT NULL DEFAULT 0,
    hidden    INTEGER,
    pinned    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (layout_id, tile_key)
);

-- Removing a layout saves a version first: a new cause, so the table is made again with it.
CREATE TABLE home_version_new (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    cause      TEXT NOT NULL CHECK (cause IN ('yaml', 'import', 'preset', 'arrange', 'restore', 'layout')),
    data       TEXT NOT NULL
);
INSERT INTO home_version_new (id, created_at, cause, data) SELECT id, created_at, cause, data FROM home_version;
DROP TABLE home_version;
ALTER TABLE home_version_new RENAME TO home_version;

-- +goose Down

DELETE FROM home_version WHERE cause = 'layout';
CREATE TABLE home_version_old (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    cause      TEXT NOT NULL CHECK (cause IN ('yaml', 'import', 'preset', 'arrange', 'restore')),
    data       TEXT NOT NULL
);
INSERT INTO home_version_old (id, created_at, cause, data) SELECT id, created_at, cause, data FROM home_version;
DROP TABLE home_version;
ALTER TABLE home_version_old RENAME TO home_version;

DROP TABLE home_layout_tile;
DROP TABLE home_layout_group;
DROP TABLE home_layout;
