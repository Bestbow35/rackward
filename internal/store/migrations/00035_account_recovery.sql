-- Resetting and changing the password in the app (decision 0044).
-- (Number 34 is not used: an unreleased build had a migration with that number,
-- and a database that ran it would skip a new one.)

-- +goose Up

-- recovery_hash: SHA-256 (hex) of the one-time recovery code, '' = none made.
ALTER TABLE admin_account ADD COLUMN recovery_hash TEXT NOT NULL DEFAULT '';
-- replaces_config: fingerprint of the config's admin_password_hash this account
-- stands in for, after its password was changed in the app. It applies only
-- while the config still holds that hash. '' = an account made in the app.
ALTER TABLE admin_account ADD COLUMN replaces_config TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE admin_account DROP COLUMN replaces_config;
ALTER TABLE admin_account DROP COLUMN recovery_hash;
