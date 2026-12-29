-- Private networks over the internet (decision 0178): the machines a Headscale server knows, as of its last read
-- (model.PrivateNet).

-- +goose Up
CREATE TABLE private_net (
    source TEXT PRIMARY KEY,
    data   TEXT NOT NULL
);

-- +goose Down
DROP TABLE private_net;
