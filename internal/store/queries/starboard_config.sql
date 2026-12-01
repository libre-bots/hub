-- name: UpdateStarboardSettings :one
WITH d AS (
    SELECT sqlc.arg(guild_id)::bigint AS guild_id,
        sqlc.arg(enabled)::boolean AS enabled,
        sqlc.narg(channel_id)::bigint AS channel_id,
        sqlc.arg(required)::integer AS required,
        sqlc.narg(remove_at)::integer AS remove_at,
        sqlc.arg(self_stars)::boolean AS self_stars,
        sqlc.arg(filter_bots)::boolean AS filter_bots,
        sqlc.arg(react_on_post)::starboard_react_on_post AS react_on_post,
        sqlc.arg(sync_edits)::boolean AS sync_edits,
        sqlc.arg(sync_deletes)::boolean AS sync_deletes,
        sqlc.arg(on_post_deleted)::starboard_on_post_deleted AS on_post_deleted,
        sqlc.arg(name_style)::starboard_name_style AS name_style,
        sqlc.arg(mention_author)::boolean AS mention_author,
        sqlc.arg(show_avatar)::boolean AS show_avatar,
        sqlc.arg(show_reply)::boolean AS show_reply,
        sqlc.arg(reupload_attachments)::boolean AS reupload_attachments,
        sqlc.arg(jump_link)::starboard_jump_link AS jump_link,
        sqlc.arg(links_as_text)::boolean AS links_as_text,
        sqlc.arg(post_style)::starboard_post_style AS post_style,
        sqlc.arg(max_content)::integer AS max_content,
        sqlc.arg(max_images)::integer AS max_images,
        sqlc.arg(max_embeds)::integer AS max_embeds,
        sqlc.arg(now)::timestamptz AS updated_at
)
UPDATE starboard_settings s SET
    enabled = CASE WHEN sqlc.arg(set_enabled)::boolean THEN d.enabled ELSE s.enabled END,
    channel_id = CASE WHEN sqlc.arg(set_channel_id)::boolean THEN d.channel_id ELSE s.channel_id END,
    required = CASE WHEN sqlc.arg(set_required)::boolean THEN d.required ELSE s.required END,
    remove_at = CASE WHEN sqlc.arg(set_remove_at)::boolean THEN d.remove_at ELSE s.remove_at END,
    self_stars = CASE WHEN sqlc.arg(set_self_stars)::boolean THEN d.self_stars ELSE s.self_stars END,
    filter_bots = CASE WHEN sqlc.arg(set_filter_bots)::boolean THEN d.filter_bots ELSE s.filter_bots END,
    react_on_post = CASE WHEN sqlc.arg(set_react_on_post)::boolean THEN d.react_on_post ELSE s.react_on_post END,
    sync_edits = CASE WHEN sqlc.arg(set_sync_edits)::boolean THEN d.sync_edits ELSE s.sync_edits END,
    sync_deletes = CASE WHEN sqlc.arg(set_sync_deletes)::boolean THEN d.sync_deletes ELSE s.sync_deletes END,
    on_post_deleted = CASE WHEN sqlc.arg(set_on_post_deleted)::boolean THEN d.on_post_deleted ELSE s.on_post_deleted END,
    name_style = CASE WHEN sqlc.arg(set_name_style)::boolean THEN d.name_style ELSE s.name_style END,
    mention_author = CASE WHEN sqlc.arg(set_mention_author)::boolean THEN d.mention_author ELSE s.mention_author END,
    show_avatar = CASE WHEN sqlc.arg(set_show_avatar)::boolean THEN d.show_avatar ELSE s.show_avatar END,
    show_reply = CASE WHEN sqlc.arg(set_show_reply)::boolean THEN d.show_reply ELSE s.show_reply END,
    reupload_attachments = CASE WHEN sqlc.arg(set_reupload_attachments)::boolean THEN d.reupload_attachments ELSE s.reupload_attachments END,
    jump_link = CASE WHEN sqlc.arg(set_jump_link)::boolean THEN d.jump_link ELSE s.jump_link END,
    links_as_text = CASE WHEN sqlc.arg(set_links_as_text)::boolean THEN d.links_as_text ELSE s.links_as_text END,
    post_style = CASE WHEN sqlc.arg(set_post_style)::boolean THEN d.post_style ELSE s.post_style END,
    max_content = CASE WHEN sqlc.arg(set_max_content)::boolean THEN d.max_content ELSE s.max_content END,
    max_images = CASE WHEN sqlc.arg(set_max_images)::boolean THEN d.max_images ELSE s.max_images END,
    max_embeds = CASE WHEN sqlc.arg(set_max_embeds)::boolean THEN d.max_embeds ELSE s.max_embeds END,
    updated_at = d.updated_at
FROM d
WHERE s.guild_id = d.guild_id
RETURNING s.*;

-- name: GetStarboardSettings :one
SELECT * FROM starboard_settings WHERE guild_id = sqlc.arg(guild_id);

-- name: LockStarboardConfig :exec
-- Creating and deleting a config both take this lock first, so a delete never removes half of a config being created.
SELECT pg_advisory_xact_lock(sqlc.arg(guild_id)::bigint);

-- name: InsertStarboardDefaults :execrows
INSERT INTO starboard_settings (guild_id, updated_at) VALUES (sqlc.arg(guild_id), sqlc.arg(now))
ON CONFLICT (guild_id) DO NOTHING;

-- name: TouchStarboardSettings :exec
UPDATE starboard_settings SET updated_at = sqlc.arg(now) WHERE guild_id = sqlc.arg(guild_id);

-- name: DeleteStarboardSettings :exec
DELETE FROM starboard_settings WHERE guild_id = sqlc.arg(guild_id);

-- name: ListStarboardEmojis :many
SELECT unicode, custom_id, kind FROM starboard_emojis
WHERE guild_id = sqlc.arg(guild_id) AND scope = sqlc.arg(scope)
ORDER BY position;

-- name: DeleteStarboardEmojis :exec
DELETE FROM starboard_emojis WHERE guild_id = sqlc.arg(guild_id) AND scope = sqlc.arg(scope);

-- name: InsertStarboardEmoji :exec
INSERT INTO starboard_emojis (guild_id, scope, position, unicode, custom_id, kind)
VALUES (sqlc.arg(guild_id), sqlc.arg(scope), sqlc.arg(position), sqlc.narg(unicode), sqlc.narg(custom_id), sqlc.arg(kind));

-- name: ListStarboardTiers :many
SELECT threshold, unicode, custom_id, color FROM starboard_tiers
WHERE guild_id = sqlc.arg(guild_id) AND scope = sqlc.arg(scope)
ORDER BY threshold;

-- name: DeleteStarboardTiers :exec
DELETE FROM starboard_tiers WHERE guild_id = sqlc.arg(guild_id) AND scope = sqlc.arg(scope);

-- name: InsertStarboardTier :exec
INSERT INTO starboard_tiers (guild_id, scope, threshold, unicode, custom_id, color)
VALUES (sqlc.arg(guild_id), sqlc.arg(scope), sqlc.arg(threshold), sqlc.narg(unicode), sqlc.narg(custom_id), sqlc.narg(color));

-- name: ListStarboardSettingsOnShards :many
SELECT * FROM starboard_settings
WHERE (guild_id >> 22) % sqlc.arg(shard_count)::bigint = ANY(sqlc.arg(shard_ids)::bigint[])
ORDER BY guild_id;

-- name: ListStarboardEmojisOnShards :many
SELECT guild_id, unicode, custom_id, kind FROM starboard_emojis
WHERE scope = 0 AND (guild_id >> 22) % sqlc.arg(shard_count)::bigint = ANY(sqlc.arg(shard_ids)::bigint[])
ORDER BY guild_id, position;

-- name: ListStarboardTiersOnShards :many
SELECT guild_id, threshold, unicode, custom_id, color FROM starboard_tiers
WHERE scope = 0 AND (guild_id >> 22) % sqlc.arg(shard_count)::bigint = ANY(sqlc.arg(shard_ids)::bigint[])
ORDER BY guild_id, threshold;
