-- +goose Up
-- Nullable and without a default: adding them rewrites nothing, and the
-- previous release, which does not know them, keeps working.
ALTER TABLE shld_custom_providers
ADD COLUMN IF NOT EXISTS audience VARCHAR(255),
ADD COLUMN IF NOT EXISTS issuer VARCHAR(255);

-- +goose Down
ALTER TABLE shld_custom_providers
DROP COLUMN IF EXISTS audience,
DROP COLUMN IF EXISTS issuer;
