-- M25: public share links (decision 0041). Written only by the API.

-- +goose Up

-- A frozen, scrubbed snapshot served logged-out at /share/<token>. spec is
-- what was chosen (JSON: images + options) so Refresh can redraw it; parts the
-- drawn SVGs (JSON: [{name, title, svg}]). Revoking deletes the row.
CREATE TABLE share (
    id          INTEGER PRIMARY KEY,
    token       TEXT NOT NULL UNIQUE,
    title       TEXT NOT NULL,
    spec        TEXT NOT NULL,
    parts       TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    expires_at  TEXT,          -- NULL = never
    created_by  TEXT NOT NULL DEFAULT '',
    views       INTEGER NOT NULL DEFAULT 0,
    last_viewed TEXT
);

-- +goose Down
DROP TABLE share;
