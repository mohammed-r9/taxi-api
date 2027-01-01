-- +goose Up
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ DEFAULT NULL;

-- +goose Down
ALTER TABLE sessions DROP COLUMN IF EXISTS revoked_at;
