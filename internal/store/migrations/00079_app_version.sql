-- What the web apps in containers, VMs and other machines run (decision 0147), as they say it themselves. Written only by the
-- app version loop. A row goes with its service.

-- +goose Up
CREATE TABLE app_version (
  service_id INTEGER PRIMARY KEY REFERENCES service (id) ON DELETE CASCADE,
  app        TEXT NOT NULL,                  -- fingerprint slug, as in web_ident
  version    TEXT NOT NULL DEFAULT '',       -- '' = it never said
  since      TEXT NOT NULL DEFAULT '',       -- when this version was first seen
  read_at    TEXT NOT NULL,
  error      TEXT NOT NULL DEFAULT ''        -- why the last read said nothing; 'login' = it needs one
);

-- +goose Down
DROP TABLE app_version;
