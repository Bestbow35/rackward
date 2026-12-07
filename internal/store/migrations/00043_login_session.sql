-- Login sessions (decision 0061, amends 0009): kept so a restart, an update above all, doesn't sign
-- anyone out. Only the SHA-256 of the cookie's token is kept, so a copy of the database or a backup
-- can't be used to sign in. cred ties a session to the password it was opened with: a new one in the
-- config, or an account removed and made again, ends it.

-- +goose Up
CREATE TABLE login_session (
  hash       TEXT PRIMARY KEY,   -- hex SHA-256 of the cookie's token
  cred       TEXT NOT NULL,      -- hex SHA-256 of the password hash it was opened with
  expires_at INTEGER NOT NULL    -- Unix seconds
);

-- +goose Down
DROP TABLE login_session;
