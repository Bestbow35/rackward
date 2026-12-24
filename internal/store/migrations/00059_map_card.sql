-- How a device's card looks on the map (decision 0123), beside its place in layout and shared by every browser like it.
-- Written only by the UI (PUT /api/layout), never by discovery. No row: the usual card.
--   w, h: its size in map pixels; NULL = as wide as usual, as tall as what it lists
--   look: words, separated by spaces (store.CardWords): what is folded away, or listed in full

-- +goose Up
CREATE TABLE map_card (
    device_id  TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    w          INTEGER,
    h          INTEGER,
    look       TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE map_card;
