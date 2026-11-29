-- M10: the start page (decision 0024).

-- +goose Up

-- What a web service or a source's web UI answered when Rackward read its page:
-- the app it was recognised as, its title and its own icon. Key: "service:<id>"
-- or "source:<name>". Written only by the home loop; rows for keys that no
-- longer exist are pruned by it.
CREATE TABLE web_ident (
    key        TEXT PRIMARY KEY,
    target     TEXT NOT NULL,                  -- the URL that was read
    ok         INTEGER NOT NULL DEFAULT 0 CHECK (ok IN (0, 1)),
    status     INTEGER NOT NULL DEFAULT 0,     -- HTTP status of the last page
    app        TEXT NOT NULL DEFAULT '',       -- fingerprint slug, '' = not recognised
    title      TEXT NOT NULL DEFAULT '',
    final_url  TEXT NOT NULL DEFAULT '',
    icon       BLOB,
    icon_type  TEXT NOT NULL DEFAULT '',
    icon_hash  TEXT NOT NULL DEFAULT '',
    error      TEXT NOT NULL DEFAULT '',
    read_at    TEXT NOT NULL
);

-- The user's own choices for a tile, and links added by hand (key "link:<n>",
-- manual = 1, url set). Written only by the API; discovery never touches it.
-- hidden: NULL = the default for that tile, 0 = shown, 1 = hidden.
CREATE TABLE home_tile (
    key        TEXT PRIMARY KEY,
    name       TEXT NOT NULL DEFAULT '',
    category   TEXT NOT NULL DEFAULT '',
    url        TEXT NOT NULL DEFAULT '',
    hidden     INTEGER CHECK (hidden IS NULL OR hidden IN (0, 1)),
    pinned     INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
    position   INTEGER NOT NULL DEFAULT 0,
    manual     INTEGER NOT NULL DEFAULT 0 CHECK (manual IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- Small settings changed in the UI (the default page).
CREATE TABLE ui_setting (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- +goose Down
DROP TABLE ui_setting;
DROP TABLE home_tile;
DROP TABLE web_ident;
