-- An asset that is used past its end of life on purpose (decision 0163). It holds for the date it was said about
-- (eol_accepted_for) and, with eol_review, until that day.

-- +goose Up
ALTER TABLE asset ADD COLUMN eol_accepted_for TEXT NOT NULL DEFAULT '';
ALTER TABLE asset ADD COLUMN eol_accepted_note TEXT NOT NULL DEFAULT '';
ALTER TABLE asset ADD COLUMN eol_accepted_by TEXT NOT NULL DEFAULT '';
ALTER TABLE asset ADD COLUMN eol_accepted_at TEXT NOT NULL DEFAULT '';
ALTER TABLE asset ADD COLUMN eol_review TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE asset DROP COLUMN eol_review;
ALTER TABLE asset DROP COLUMN eol_accepted_at;
ALTER TABLE asset DROP COLUMN eol_accepted_by;
ALTER TABLE asset DROP COLUMN eol_accepted_note;
ALTER TABLE asset DROP COLUMN eol_accepted_for;
