-- View-only users (decision 0145): people and programs that look and change nothing. The admin stays in admin_account.
-- api_token.user_id and login_session.user_id say whose they are; NULL = the admin account, so everything from before this
-- stays as it was. They go with their user (CASCADE), never SET NULL: that would hand a deleted user's token to the admin.

-- +goose Up
CREATE TABLE user_account (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,   -- never handed out again
  username      TEXT NOT NULL COLLATE NOCASE UNIQUE,
  role          TEXT NOT NULL DEFAULT 'viewer' CHECK (role IN ('viewer', 'admin')),  -- nothing makes an admin here yet
  password_hash TEXT NOT NULL DEFAULT '',            -- bcrypt; '' = can't sign in with a password
  enabled       INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  stay          INTEGER NOT NULL DEFAULT 0 CHECK (stay IN (0, 1)),   -- stays signed in for a year
  comment       TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL,
  created_by    TEXT NOT NULL DEFAULT '',
  last_login_at TEXT
);
ALTER TABLE api_token     ADD COLUMN user_id INTEGER REFERENCES user_account (id) ON DELETE CASCADE;
ALTER TABLE login_session ADD COLUMN user_id INTEGER REFERENCES user_account (id) ON DELETE CASCADE;

-- +goose Down
-- Before the column goes: without it, a user's token or session would count as the admin's.
DELETE FROM api_token WHERE user_id IS NOT NULL;
DELETE FROM login_session WHERE user_id IS NOT NULL;
ALTER TABLE login_session DROP COLUMN user_id;
ALTER TABLE api_token DROP COLUMN user_id;
DROP TABLE user_account;
