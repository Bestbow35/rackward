-- "Arrange Home for me" is offered once, after a new install's first scan (decision 0106). An install that has
-- scanned already isn't new: its Home stays as it is, without the offer. Arrange Home is under Edit → More there.

-- +goose Up

INSERT OR IGNORE INTO ui_setting (key, value)
SELECT 'home_arrange_offered', '1' WHERE EXISTS (SELECT 1 FROM device);

-- +goose Down

DELETE FROM ui_setting WHERE key = 'home_arrange_offered';
