-- M7: health tracking (decision 0016). The health table itself is from 00002:
-- one row per device + kind + name; detail holds the reasons, the facts
-- (used %, endurance left, last scrub / good backup) and display extras.

-- +goose Up
ALTER TABLE health ADD COLUMN since   TEXT;  -- when status last changed
ALTER TABLE health ADD COLUMN read_at TEXT;  -- last fresh read
CREATE INDEX health_by_status ON health (status);

-- +goose Down
DROP INDEX health_by_status;
ALTER TABLE health DROP COLUMN read_at;
ALTER TABLE health DROP COLUMN since;
