-- M36 (decisions 0065, 0072): Home's info strip, tabs and group layout, bookmarks, background image, and the
-- homepage.* labels the docker collector keeps.

-- +goose Up

-- A group's layout (services and bookmarks share names, as in Homepage's settings.yaml layout):
-- style: '' or 'row' = cards side by side in `columns` (0 = as many as fit); 'column' = cards stacked, and the
-- group sits beside other column groups. icon: a bundled icon's name ('' = none). tab: the tab it shows on
-- ('' = every tab). hide_header: no heading.
ALTER TABLE home_group ADD COLUMN style TEXT NOT NULL DEFAULT '' CHECK (style IN ('', 'row', 'column'));
ALTER TABLE home_group ADD COLUMN icon TEXT NOT NULL DEFAULT '';
ALTER TABLE home_group ADD COLUMN tab TEXT NOT NULL DEFAULT '';
ALTER TABLE home_group ADD COLUMN hide_header INTEGER NOT NULL DEFAULT 0 CHECK (hide_header IN (0, 1));

-- A bookmark: a link with an abbreviation or a bundled icon and a description, in a group. Written only by the API.
CREATE TABLE home_bookmark (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    grp         TEXT NOT NULL,
    name        TEXT NOT NULL,
    abbr        TEXT NOT NULL DEFAULT '',
    icon        TEXT NOT NULL DEFAULT '',
    url         TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    position    INTEGER NOT NULL DEFAULT 0
);

-- One item of the info strip, in order. kind: greeting | datetime | logo | search (drawn by the page, settings
-- is a JSON object of its options) or widget (a home_widget on the card key 'info', widget_id).
CREATE TABLE home_info (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    kind      TEXT NOT NULL CHECK (kind IN ('greeting', 'datetime', 'logo', 'search', 'widget')),
    position  INTEGER NOT NULL DEFAULT 0,
    settings  TEXT NOT NULL DEFAULT '{}',
    widget_id INTEGER NOT NULL DEFAULT 0
);

-- Home's background image (one), uploaded like a floor plan: raster only, checked by content.
CREATE TABLE home_background (
    id   INTEGER PRIMARY KEY CHECK (id = 1),
    data BLOB NOT NULL,
    type TEXT NOT NULL,
    hash TEXT NOT NULL
);

-- A container's homepage.* labels, minus any that carry a credential (JSON object; docker collector, M36).
ALTER TABLE device ADD COLUMN home_labels TEXT NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE device DROP COLUMN home_labels;
DROP TABLE home_background;
DROP TABLE home_info;
DROP TABLE home_bookmark;
ALTER TABLE home_group DROP COLUMN hide_header;
ALTER TABLE home_group DROP COLUMN tab;
ALTER TABLE home_group DROP COLUMN icon;
ALTER TABLE home_group DROP COLUMN style;
