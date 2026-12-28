-- Acknowledging, reminders, and warnings that stay open (decision 0173).
-- incident.warning: something needs a look but works; it is open until that is over. acked_at: '' = nobody acknowledged it.
-- told: what the last message about it knew, to tell when it gets worse. notification.again: '' = the first message,
-- 'reminder' or 'worse' = one more about the same thing. remind_s: how often a rule made in the app reminds, 0 = never.

-- +goose Up
ALTER TABLE incident ADD COLUMN warning INTEGER NOT NULL DEFAULT 0 CHECK (warning IN (0, 1));
ALTER TABLE incident ADD COLUMN acked_at TEXT NOT NULL DEFAULT '';
ALTER TABLE incident ADD COLUMN acked_by TEXT NOT NULL DEFAULT '';
ALTER TABLE incident ADD COLUMN told TEXT NOT NULL DEFAULT '';
ALTER TABLE notification ADD COLUMN again TEXT NOT NULL DEFAULT '' CHECK (again IN ('', 'reminder', 'worse'));
ALTER TABLE alert_rule ADD COLUMN remind_s INTEGER NOT NULL DEFAULT 0;

-- A warning was told once and closed. What still needs a look is open again, without another message.
UPDATE incident SET notice = 0, warning = 1, state = 'open', resolved_at = '' WHERE id IN (
    SELECT max(i.id) FROM incident i JOIN health h ON i.key = 'health:' || h.device_id || '/' || h.kind || '/' || h.name
    WHERE i.notice = 1 AND h.status = 'warning' GROUP BY i.key);

-- +goose Down
UPDATE incident SET notice = 1, state = 'resolved', resolved_at = opened_at WHERE warning = 1;
ALTER TABLE alert_rule DROP COLUMN remind_s;
ALTER TABLE notification DROP COLUMN again;
ALTER TABLE incident DROP COLUMN told;
ALTER TABLE incident DROP COLUMN acked_by;
ALTER TABLE incident DROP COLUMN acked_at;
ALTER TABLE incident DROP COLUMN warning;
