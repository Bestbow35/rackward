-- Home's sections and group widths (decision 0082).

-- +goose Up

-- parent: "" = on the page itself, else the group this one sits inside (one level: a group with groups in it
-- sits on the page). width: how much of its row the group takes, in twelfths: 0 = automatic (side by side for
-- stacked groups, the whole row otherwise), 3, 4, 6, 8, 9 or 12.
ALTER TABLE home_group ADD COLUMN parent TEXT NOT NULL DEFAULT '';
ALTER TABLE home_group ADD COLUMN width INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE home_group DROP COLUMN width;
ALTER TABLE home_group DROP COLUMN parent;
