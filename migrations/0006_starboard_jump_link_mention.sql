-- +goose Up
ALTER TABLE starboard_settings ALTER COLUMN jump_link SET DEFAULT 'mention';

-- +goose Down
ALTER TABLE starboard_settings ALTER COLUMN jump_link SET DEFAULT 'button';
