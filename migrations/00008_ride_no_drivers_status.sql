-- +goose Up
-- +goose StatementBegin
    ALTER TYPE ride_status ADD VALUE IF NOT EXISTS 'no_drivers';
-- +goose StatementEnd

-- +goose Down
