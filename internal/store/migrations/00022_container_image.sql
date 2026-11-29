-- M14: a container's image (decision 0029), kept for the update tracker (M19).

-- +goose Up
-- image: the reference it runs ("nginx:1.27", "ghcr.io/org/app:latest");
-- image_digest: the registry digest of that image ("sha256:…"), '' when it
-- has none (built locally). Empty for everything that isn't a container.
ALTER TABLE device ADD COLUMN image TEXT NOT NULL DEFAULT '';
ALTER TABLE device ADD COLUMN image_digest TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE device DROP COLUMN image_digest;
ALTER TABLE device DROP COLUMN image;
