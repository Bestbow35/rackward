-- A disk, pool, storage… in trouble that the user said is fine as it is (decision 0190), with how bad it was and why then:
-- the word holds for that, not for something else going wrong with it. guest_fine_off (00072) now also holds machines.

-- +goose Up
CREATE TABLE health_accepted (
    device_id   TEXT NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    name        TEXT NOT NULL,
    status      TEXT NOT NULL CHECK (status IN ('warning', 'degraded')),
    reasons     TEXT NOT NULL DEFAULT '[]',
    note        TEXT NOT NULL DEFAULT '',
    accepted_by TEXT NOT NULL DEFAULT '',
    accepted_at TEXT NOT NULL,
    PRIMARY KEY (device_id, kind, name)
) WITHOUT ROWID;

-- +goose Down
DROP TABLE health_accepted;
