-- M6b: the media stack (decision 0012). The pipeline is rewritten by every
-- media round (SaveMedia): apps (stages) with their last reading, the edges
-- between them, and the requests followed through them. Events get a subject
-- key for things that aren't devices, links or services (app:<name>, request:<app>/<id>).

-- +goose Up
CREATE TABLE media_app (
    name       TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    url        TEXT NOT NULL,
    version    TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL CHECK (status IN ('up', 'down')),
    health     TEXT NOT NULL CHECK (health IN ('ok', 'degraded', 'down')),
    error      TEXT NOT NULL DEFAULT '',
    fails      INTEGER NOT NULL DEFAULT 0,
    since      TEXT NOT NULL DEFAULT '',
    checked_at TEXT NOT NULL DEFAULT '',
    device_id  TEXT REFERENCES device (id) ON DELETE SET NULL,
    service_id INTEGER REFERENCES service (id) ON DELETE SET NULL,
    aliases    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(aliases)),         -- host:port other apps reach it at
    alias_services TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(alias_services)), -- checked services at those
    issues     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(issues)),
    stats      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(stats))
);

CREATE TABLE media_edge (
    from_app  TEXT NOT NULL,
    to_app    TEXT NOT NULL,
    role      TEXT NOT NULL,
    detail    TEXT NOT NULL DEFAULT '',
    last_seen TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (from_app, to_app, role)
);

CREATE TABLE media_request (
    app          TEXT NOT NULL,                 -- the Seerr app
    id           INTEGER NOT NULL,              -- Seerr's request ID
    type         TEXT NOT NULL,
    title        TEXT NOT NULL DEFAULT '',
    year         INTEGER NOT NULL DEFAULT 0,
    stage        TEXT NOT NULL,
    stage_app    TEXT NOT NULL DEFAULT '',
    since        TEXT NOT NULL DEFAULT '',
    stuck        INTEGER NOT NULL DEFAULT 0 CHECK (stuck IN (0, 1)),
    blocked      TEXT NOT NULL DEFAULT '',
    reason       TEXT NOT NULL DEFAULT '',
    progress     REAL NOT NULL DEFAULT -1,
    detail       TEXT NOT NULL DEFAULT '',
    requested_at TEXT NOT NULL DEFAULT '',
    available_at TEXT NOT NULL DEFAULT '',
    steps        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(steps)),
    updated_at   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (app, id)
);

ALTER TABLE event ADD COLUMN subject TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE event DROP COLUMN subject;
DROP TABLE media_request;
DROP TABLE media_edge;
DROP TABLE media_app;
