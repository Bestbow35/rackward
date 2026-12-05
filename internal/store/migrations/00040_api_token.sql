-- API tokens (M27, decision 0055): read-only access for a dashboard, Prometheus, Home Assistant
-- or an AI client. Only the SHA-256 of the secret is kept; the secret is shown once, when made.

-- +goose Up
CREATE TABLE api_token (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  name           TEXT NOT NULL,
  hash           TEXT NOT NULL UNIQUE,   -- hex SHA-256 of the whole secret ("rwt_…")
  hint           TEXT NOT NULL,          -- the last 4 characters of the secret, to tell tokens apart
  scopes         TEXT NOT NULL,          -- JSON array: read | metrics | mcp
  created_at     TEXT NOT NULL,
  created_by     TEXT NOT NULL DEFAULT '',
  expires_at     TEXT,
  last_used_at   TEXT,
  last_used_from TEXT NOT NULL DEFAULT '',
  revoked_at     TEXT
);

-- +goose Down
DROP TABLE api_token;
