-- +goose Up
CREATE TABLE starboard_post_deletions (
    guild_id      BIGINT      NOT NULL,
    channel_id    BIGINT      NOT NULL,
    message_id    BIGINT      NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL,
    handed_out_at TIMESTAMPTZ,
    PRIMARY KEY (guild_id, message_id)
);

-- +goose Down
DROP TABLE starboard_post_deletions;
