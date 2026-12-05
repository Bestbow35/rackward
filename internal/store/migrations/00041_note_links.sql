-- M29: links between notes and what they're about, and review dates (decision 0057).
-- Written only by the API, in the same transaction as the note.

-- +goose Up

-- Every [[link]] in a note's latest text, rewritten each time the note is
-- saved. kind: note (target = the note's ID), title (a note by its title,
-- lower-cased: resolved when read, so it follows renames and new notes),
-- device (target = its ID), service (target = its number). No foreign key
-- to the target: a note outlives what it mentions.
CREATE TABLE note_link (
    note_id INTEGER NOT NULL REFERENCES note (id) ON DELETE CASCADE,
    kind    TEXT NOT NULL CHECK (kind IN ('note', 'title', 'device', 'service')),
    target  TEXT NOT NULL,
    PRIMARY KEY (note_id, kind, target)
);
CREATE INDEX note_link_by_target ON note_link (kind, target);

-- How often a note should be read again (months; 0 = never) and when it
-- last was: set by every save that changes it and by "Mark reviewed".
ALTER TABLE note ADD COLUMN review_every INTEGER NOT NULL DEFAULT 0 CHECK (review_every IN (0, 3, 6, 12));
ALTER TABLE note ADD COLUMN reviewed_at TEXT NOT NULL DEFAULT '';
UPDATE note SET reviewed_at = updated_at;

-- +goose Down
DROP INDEX note_link_by_target;
DROP TABLE note_link;
ALTER TABLE note DROP COLUMN review_every;
ALTER TABLE note DROP COLUMN reviewed_at;
