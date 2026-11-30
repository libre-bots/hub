-- +goose Up
CREATE TYPE starboard_react_on_post AS ENUM ('none', 'upvote', 'upvote_downvote');
CREATE TYPE starboard_on_post_deleted AS ENUM ('nothing', 'repost', 'freeze', 'trash');
CREATE TYPE starboard_name_style AS ENUM ('nickname', 'display_name', 'username');
CREATE TYPE starboard_jump_link AS ENUM ('button', 'link', 'mention');
CREATE TYPE starboard_post_style AS ENUM ('copy', 'forward');
CREATE TYPE starboard_emoji_kind AS ENUM ('up', 'down');
CREATE TYPE starboard_entry_state AS ENUM ('claimed', 'posted', 'off');

CREATE TABLE starboard_settings (
    guild_id             BIGINT      PRIMARY KEY,
    enabled              BOOLEAN                   NOT NULL DEFAULT false,
    channel_id           BIGINT,
    required             INTEGER                   NOT NULL DEFAULT 3,
    remove_at            INTEGER,
    self_stars           BOOLEAN                   NOT NULL DEFAULT false,
    filter_bots          BOOLEAN                   NOT NULL DEFAULT false,
    react_on_post        starboard_react_on_post   NOT NULL DEFAULT 'upvote',
    sync_edits           BOOLEAN                   NOT NULL DEFAULT true,
    sync_deletes         BOOLEAN                   NOT NULL DEFAULT true,
    on_post_deleted      starboard_on_post_deleted NOT NULL DEFAULT 'freeze',
    name_style           starboard_name_style      NOT NULL DEFAULT 'display_name',
    mention_author       BOOLEAN                   NOT NULL DEFAULT false,
    show_avatar          BOOLEAN                   NOT NULL DEFAULT true,
    show_reply           BOOLEAN                   NOT NULL DEFAULT true,
    reupload_attachments BOOLEAN                   NOT NULL DEFAULT false,
    jump_link            starboard_jump_link       NOT NULL DEFAULT 'button',
    links_as_text        BOOLEAN                   NOT NULL DEFAULT false,
    post_style           starboard_post_style      NOT NULL DEFAULT 'copy',
    max_content          INTEGER                   NOT NULL DEFAULT 1000 CHECK (max_content BETWEEN 1 AND 4000),
    max_images           INTEGER                   NOT NULL DEFAULT 4 CHECK (max_images BETWEEN 0 AND 10),
    max_embeds           INTEGER                   NOT NULL DEFAULT 4 CHECK (max_embeds BETWEEN 0 AND 10),
    updated_at           TIMESTAMPTZ               NOT NULL,
    CONSTRAINT starboard_settings_required CHECK (required BETWEEN 1 AND 1000),
    CONSTRAINT starboard_settings_remove_at CHECK (remove_at IS NULL OR (remove_at >= 0 AND remove_at < required)),
    CONSTRAINT starboard_settings_enabled_channel CHECK (NOT enabled OR channel_id IS NOT NULL)
);

CREATE TABLE starboard_emojis (
    guild_id  BIGINT               NOT NULL,
    scope     BIGINT               NOT NULL DEFAULT 0,
    position  SMALLINT             NOT NULL CHECK (position BETWEEN 0 AND 9),
    unicode   TEXT,
    custom_id BIGINT,
    kind      starboard_emoji_kind NOT NULL,
    PRIMARY KEY (guild_id, scope, position),
    CHECK ((unicode IS NULL) <> (custom_id IS NULL))
);

CREATE TABLE starboard_tiers (
    guild_id  BIGINT  NOT NULL,
    scope     BIGINT  NOT NULL DEFAULT 0,
    threshold INTEGER NOT NULL,
    unicode   TEXT,
    custom_id BIGINT,
    color     INTEGER CHECK (color BETWEEN 0 AND 16777215),
    PRIMARY KEY (guild_id, scope, threshold),
    CONSTRAINT starboard_tiers_threshold CHECK (threshold >= 1),
    CHECK (num_nonnulls(unicode, custom_id) <= 1 AND num_nonnulls(unicode, custom_id, color) >= 1)
);

CREATE TABLE starboard_entries (
    guild_id         BIGINT                NOT NULL,
    message_id       BIGINT                NOT NULL,
    channel_id       BIGINT                NOT NULL,
    author_id        BIGINT                NOT NULL,
    upvotes          INTEGER               NOT NULL DEFAULT 0,
    downvotes        INTEGER               NOT NULL DEFAULT 0,
    board_channel_id BIGINT,
    post_channel_id  BIGINT,
    post_message_id  BIGINT,
    count_message_id BIGINT,
    state            starboard_entry_state NOT NULL,
    claim_token      BIGINT,
    claimed_at       TIMESTAMPTZ,
    original_deleted BOOLEAN               NOT NULL DEFAULT false,
    first_posted_at  TIMESTAMPTZ,
    created_at       TIMESTAMPTZ           NOT NULL,
    updated_at       TIMESTAMPTZ           NOT NULL,
    PRIMARY KEY (guild_id, message_id),
    CHECK (state <> 'claimed' OR (claim_token IS NOT NULL AND claimed_at IS NOT NULL)),
    CHECK (state <> 'posted' OR (post_channel_id IS NOT NULL AND post_message_id IS NOT NULL))
);

CREATE INDEX starboard_entries_author_id ON starboard_entries (author_id);
CREATE INDEX starboard_entries_post_message_id ON starboard_entries (guild_id, post_message_id);
CREATE INDEX starboard_entries_count_message_id ON starboard_entries (guild_id, count_message_id);
CREATE INDEX starboard_entries_claimed_at ON starboard_entries (claimed_at) WHERE state = 'claimed';

CREATE TABLE starboard_message_flags (
    guild_id   BIGINT      NOT NULL,
    message_id BIGINT      NOT NULL,
    locked     BOOLEAN     NOT NULL DEFAULT false,
    frozen     BOOLEAN     NOT NULL DEFAULT false,
    trashed    BOOLEAN     NOT NULL DEFAULT false,
    forced     BOOLEAN     NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (guild_id, message_id)
);

-- +goose Down
DROP TABLE starboard_message_flags;
DROP TABLE starboard_entries;
DROP TABLE starboard_tiers;
DROP TABLE starboard_emojis;
DROP TABLE starboard_settings;
DROP TYPE starboard_react_on_post;
DROP TYPE starboard_on_post_deleted;
DROP TYPE starboard_name_style;
DROP TYPE starboard_jump_link;
DROP TYPE starboard_post_style;
DROP TYPE starboard_emoji_kind;
DROP TYPE starboard_entry_state;
