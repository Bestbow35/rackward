-- What the user said is fine as it is (decision 0141). exposure_accepted: something the internet can reach, by
-- exposure.Item.Key, with how it was graded and where it went then. guest_fine_off: a VM or container that may be off.

-- +goose Up
CREATE TABLE exposure_accepted (
    key         TEXT PRIMARY KEY,
    level       TEXT NOT NULL CHECK (level IN ('danger', 'warning')),
    target      TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT '',
    accepted_by TEXT NOT NULL DEFAULT '',
    accepted_at TEXT NOT NULL
) WITHOUT ROWID;
CREATE TABLE guest_fine_off (
    device_id  TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    created_at TEXT NOT NULL
) WITHOUT ROWID;

-- +goose Down
DROP TABLE guest_fine_off;
DROP TABLE exposure_accepted;
