-- +goose Up
ALTER TABLE endpoints ADD COLUMN prebuilt_tools_json TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE endpoints DROP COLUMN prebuilt_tools_json;
