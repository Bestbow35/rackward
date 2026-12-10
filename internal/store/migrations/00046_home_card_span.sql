-- Home's live layout (decision 0073): how many grid columns a card takes.

-- +goose Up

-- span: 0 = one column (the default), 2–4 = that many columns; a card never takes more than its group has.
ALTER TABLE home_tile ADD COLUMN span INTEGER NOT NULL DEFAULT 0 CHECK (span BETWEEN 0 AND 4);

-- +goose Down
ALTER TABLE home_tile DROP COLUMN span;
