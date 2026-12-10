-- M32 (decision 0065): app widgets on the home page, its groups, and each card's description and icon.

-- +goose Up

-- One widget on a card (a card may have several). Written only by the API; values are never stored.
-- secrets: JSON object input → sealed value (internal/secret, context "widget:<id>:<input>").
-- settings: JSON object input → value (non-secret inputs). fields: JSON array of the chosen fields in
-- order, each with its own label, colour rules and hide-when-zero; [] = the widget's default fields.
-- custom: JSON array of the user's own fields (endpoint, path, label, format).
-- borrow_kind / borrow_name: a source's or media app's address and credentials are used, not copied.
CREATE TABLE home_widget (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    tile_key    TEXT NOT NULL,
    slug        TEXT NOT NULL,
    url         TEXT NOT NULL DEFAULT '',
    insecure    INTEGER NOT NULL DEFAULT 0 CHECK (insecure IN (0, 1)),
    secrets     TEXT NOT NULL DEFAULT '{}',
    settings    TEXT NOT NULL DEFAULT '{}',
    fields      TEXT NOT NULL DEFAULT '[]',
    custom      TEXT NOT NULL DEFAULT '[]',
    interval_s  INTEGER NOT NULL DEFAULT 60 CHECK (interval_s >= 10),
    list_len    INTEGER NOT NULL DEFAULT 0,
    borrow_kind TEXT NOT NULL DEFAULT '' CHECK (borrow_kind IN ('', 'source', 'media')),
    borrow_name TEXT NOT NULL DEFAULT '',
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX home_widget_tile ON home_widget (tile_key);

-- A group's look on the new Home layout (category, device or the user's own group, by name).
-- columns: 0 = as many as fit; collapsed: the section starts folded.
CREATE TABLE home_group (
    name      TEXT PRIMARY KEY,
    position  INTEGER NOT NULL DEFAULT 0,
    columns   INTEGER NOT NULL DEFAULT 0 CHECK (columns BETWEEN 0 AND 8),
    collapsed INTEGER NOT NULL DEFAULT 0 CHECK (collapsed IN (0, 1)),
    own       INTEGER NOT NULL DEFAULT 0 CHECK (own IN (0, 1))
);

-- A card's description, and the icon it shows: '' = automatic (bundled, then the app's own), a bundled
-- icon's name, or 'upload' (home_icon).
ALTER TABLE home_tile ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE home_tile ADD COLUMN icon TEXT NOT NULL DEFAULT '';

-- Icons uploaded for a card: 'main', and optionally 'other' for the other theme.
CREATE TABLE home_icon (
    tile_key TEXT NOT NULL,
    variant  TEXT NOT NULL CHECK (variant IN ('main', 'other')),
    data     BLOB NOT NULL,
    type     TEXT NOT NULL,
    hash     TEXT NOT NULL,
    PRIMARY KEY (tile_key, variant)
);

-- +goose Down
DROP TABLE home_icon;
ALTER TABLE home_tile DROP COLUMN icon;
ALTER TABLE home_tile DROP COLUMN description;
DROP TABLE home_group;
DROP INDEX home_widget_tile;
DROP TABLE home_widget;
