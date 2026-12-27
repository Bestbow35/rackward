-- Sign in with another app (decision 0146): the one OpenID Connect app people sign in with, and who came in through it.
-- A person is issuer + subject, never a name or an e-mail address: those can change, or be somebody else's tomorrow.

-- +goose Up
CREATE TABLE sign_in_app (
  id             INTEGER PRIMARY KEY CHECK (id = 1),   -- one app at most
  enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  name           TEXT NOT NULL,                        -- on the sign-in button
  issuer         TEXT NOT NULL,                        -- its address, to the letter as the app writes it
  client_id      TEXT NOT NULL,
  client_secret  TEXT NOT NULL DEFAULT '',             -- sealed (internal/secret), bound to the issuer; '' = a public client
  redirect_url   TEXT NOT NULL,
  username_claim TEXT NOT NULL DEFAULT 'preferred_username',
  groups_claim   TEXT NOT NULL DEFAULT 'groups',
  admin_group    TEXT NOT NULL DEFAULT '',             -- its members are admins; '' = roles are set in Rackward
  new_people     TEXT NOT NULL DEFAULT 'look' CHECK (new_people IN ('look', 'wait')),
  ca_cert        TEXT NOT NULL DEFAULT '',             -- PEM: the home's own CA
  updated_at     TEXT NOT NULL
);
ALTER TABLE user_account ADD COLUMN issuer  TEXT NOT NULL DEFAULT '';
ALTER TABLE user_account ADD COLUMN subject TEXT NOT NULL DEFAULT '';   -- '' = made in Rackward
CREATE UNIQUE INDEX user_account_subject ON user_account (issuer, subject) WHERE subject <> '';

-- +goose Down
-- People who came in through the app go first: without these columns nothing says that they, some of them admins, belong to it.
DELETE FROM api_token WHERE user_id IN (SELECT id FROM user_account WHERE subject <> '');
DELETE FROM login_session WHERE user_id IN (SELECT id FROM user_account WHERE subject <> '');
DELETE FROM user_account WHERE subject <> '';
DROP INDEX user_account_subject;
ALTER TABLE user_account DROP COLUMN subject;
ALTER TABLE user_account DROP COLUMN issuer;
DROP TABLE sign_in_app;
