-- The pictures of public links are captures of the real pages (decision 0132): too big for the parts column, and
-- each is read on its own. The parts column keeps their titles and sizes, and what older links hold (drawings).

-- +goose Up
CREATE TABLE share_image (
    share_id INTEGER NOT NULL REFERENCES share (id) ON DELETE CASCADE,
    n        INTEGER NOT NULL, -- its place in parts, from 0
    png      BLOB NOT NULL,
    PRIMARY KEY (share_id, n)
);

-- +goose Down
DROP TABLE share_image;
