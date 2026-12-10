-- Home cards' own colours (decision 0074): a colour and how it is laid on the card.

-- +goose Up

-- color: "" = the page's card colour, else #rrggbb. color_style: "" = a tint over the card,
-- "gradient" = fading from the colour, "solid" = the colour itself (the text picks black or white).
ALTER TABLE home_tile ADD COLUMN color TEXT NOT NULL DEFAULT '';
ALTER TABLE home_tile ADD COLUMN color_style TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE home_tile DROP COLUMN color_style;
ALTER TABLE home_tile DROP COLUMN color;
