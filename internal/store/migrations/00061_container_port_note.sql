-- Why a container's source names no port that could be checked (decision 0125): '' when it names one or says nothing.

-- +goose Up
ALTER TABLE device ADD COLUMN port_note TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE device DROP COLUMN port_note;
