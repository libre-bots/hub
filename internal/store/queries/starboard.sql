-- name: UpdateStarboardSettings :one
WITH d AS (
    SELECT sqlc.arg(guild_id)::bigint AS guild_id,
        sqlc.arg(enabled)::boolean AS enabled,
        sqlc.narg(channel_id)::bigint AS channel_id,
        sqlc.arg(required)::integer AS required,
        sqlc.narg(remove_at)::integer AS remove_at,
        sqlc.arg(self_stars)::boolean AS self_stars,
        sqlc.arg(filter_bots)::boolean AS filter_bots,
        sqlc.arg(react_on_post)::text AS react_on_post,
        sqlc.arg(sync_edits)::boolean AS sync_edits,
        sqlc.arg(sync_deletes)::boolean AS sync_deletes,
        sqlc.arg(on_post_deleted)::text AS on_post_deleted,
        sqlc.arg(name_style)::text AS name_style,
        sqlc.arg(mention_author)::boolean AS mention_author,
        sqlc.arg(show_avatar)::boolean AS show_avatar,
        sqlc.arg(show_reply)::boolean AS show_reply,
        sqlc.arg(reupload_attachments)::boolean AS reupload_attachments,
        sqlc.arg(jump_link)::text AS jump_link,
        sqlc.arg(links_as_text)::boolean AS links_as_text,
        sqlc.arg(post_style)::text AS post_style,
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

-- name: EnsureStarboardSettings :exec
INSERT INTO starboard_settings (guild_id, updated_at) VALUES (sqlc.arg(guild_id), sqlc.arg(now))
ON CONFLICT (guild_id) DO UPDATE SET updated_at = EXCLUDED.updated_at;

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

-- name: LockStarboardMessageFlags :one
SELECT * FROM starboard_message_flags
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id)
FOR UPDATE;

-- name: LockStarboardEntry :one
SELECT * FROM starboard_entries
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id)
FOR UPDATE;

-- name: InsertStarboardEntryClaim :one
INSERT INTO starboard_entries (guild_id, message_id, channel_id, author_id, upvotes, downvotes, board_channel_id, state, claim_token, claimed_at, created_at, updated_at)
VALUES (sqlc.arg(guild_id), sqlc.arg(message_id), sqlc.arg(channel_id), sqlc.arg(author_id), sqlc.arg(upvotes), sqlc.arg(downvotes), sqlc.arg(board_channel_id), 'claimed', sqlc.arg(claim_token), sqlc.arg(now)::timestamptz, sqlc.arg(now), sqlc.arg(now))
ON CONFLICT (guild_id, message_id) DO NOTHING
RETURNING *;

-- name: StoreStarboardEntryCounts :one
UPDATE starboard_entries SET upvotes = sqlc.arg(upvotes), downvotes = sqlc.arg(downvotes), updated_at = sqlc.arg(now)
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id)
RETURNING *;

-- name: ClaimStarboardEntry :one
UPDATE starboard_entries SET state = 'claimed', claim_token = sqlc.arg(claim_token), claimed_at = sqlc.arg(now)::timestamptz,
    upvotes = sqlc.arg(upvotes), downvotes = sqlc.arg(downvotes), board_channel_id = sqlc.arg(board_channel_id),
    post_channel_id = NULL, post_message_id = NULL, count_message_id = NULL, updated_at = sqlc.arg(now)
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id)
RETURNING *;

-- name: TurnStarboardEntryOff :one
UPDATE starboard_entries SET state = 'off', claim_token = NULL, claimed_at = NULL,
    upvotes = sqlc.arg(upvotes), downvotes = sqlc.arg(downvotes),
    post_channel_id = NULL, post_message_id = NULL, count_message_id = NULL, updated_at = sqlc.arg(now)
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id)
RETURNING *;

-- name: DeleteStaleStarboardClaims :execrows
DELETE FROM starboard_entries
WHERE (guild_id, message_id) IN (
    SELECT e.guild_id, e.message_id FROM starboard_entries e
    WHERE e.state = 'claimed' AND e.first_posted_at IS NULL AND e.claimed_at < sqlc.arg(cutoff)::timestamptz
    FOR UPDATE SKIP LOCKED
);

-- name: TurnStaleStarboardClaimsOff :execrows
UPDATE starboard_entries SET state = 'off', claim_token = NULL, claimed_at = NULL,
    post_channel_id = NULL, post_message_id = NULL, count_message_id = NULL, updated_at = sqlc.arg(now)
WHERE (guild_id, message_id) IN (
    SELECT e.guild_id, e.message_id FROM starboard_entries e
    WHERE e.state = 'claimed' AND e.first_posted_at IS NOT NULL AND e.claimed_at < sqlc.arg(cutoff)::timestamptz
    FOR UPDATE SKIP LOCKED
);

-- name: DeleteStarboardEntry :exec
DELETE FROM starboard_entries WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id);

-- name: ConfirmStarboardPost :one
UPDATE starboard_entries SET state = 'posted', post_channel_id = sqlc.arg(post_channel_id)::bigint,
    post_message_id = sqlc.arg(post_message_id)::bigint, count_message_id = sqlc.narg(count_message_id),
    claim_token = NULL, claimed_at = NULL, first_posted_at = COALESCE(first_posted_at, sqlc.arg(now)), updated_at = sqlc.arg(now)
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id)
    AND state = 'claimed' AND claim_token = sqlc.arg(claim_token)
RETURNING upvotes, downvotes;

-- name: GetConfirmedStarboardPost :one
SELECT upvotes, downvotes FROM starboard_entries
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id) AND state = 'posted'
    AND post_channel_id = sqlc.arg(post_channel_id)::bigint AND post_message_id = sqlc.arg(post_message_id)::bigint
    AND count_message_id IS NOT DISTINCT FROM sqlc.narg(count_message_id)::bigint;

-- name: FindStarboardEntryMessageByPost :one
SELECT message_id FROM starboard_entries
WHERE guild_id = sqlc.arg(guild_id) AND (post_message_id = sqlc.arg(id)::bigint OR count_message_id = sqlc.arg(id)::bigint)
LIMIT 1;

-- name: DeleteStarboardMessageFlags :exec
DELETE FROM starboard_message_flags WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id);

-- name: TakeStarboardEntry :one
DELETE FROM starboard_entries WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id)
RETURNING *;

-- name: MarkStarboardEntryOriginalDeleted :exec
UPDATE starboard_entries SET original_deleted = true, updated_at = sqlc.arg(now)
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id);

-- name: FreezeStarboardMessage :one
INSERT INTO starboard_message_flags (guild_id, message_id, frozen, trashed, updated_at)
VALUES (sqlc.arg(guild_id), sqlc.arg(message_id), true, sqlc.arg(trashed), sqlc.arg(now))
ON CONFLICT (guild_id, message_id) DO UPDATE SET
    frozen = true, trashed = starboard_message_flags.trashed OR EXCLUDED.trashed, updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: ListStarboardEntriesByAuthor :many
SELECT e.*,
    COALESCE(f.locked, false)::boolean AS locked,
    COALESCE(f.frozen, false)::boolean AS frozen,
    COALESCE(f.trashed, false)::boolean AS trashed,
    COALESCE(f.forced, false)::boolean AS forced
FROM starboard_entries e
LEFT JOIN starboard_message_flags f ON f.guild_id = e.guild_id AND f.message_id = e.message_id
WHERE e.author_id = sqlc.arg(author_id)
ORDER BY e.guild_id, e.message_id;

-- name: GetStarboardEntry :one
SELECT e.*,
    COALESCE(f.locked, false)::boolean AS locked,
    COALESCE(f.frozen, false)::boolean AS frozen,
    COALESCE(f.trashed, false)::boolean AS trashed,
    COALESCE(f.forced, false)::boolean AS forced
FROM starboard_entries e
LEFT JOIN starboard_message_flags f ON f.guild_id = e.guild_id AND f.message_id = e.message_id
WHERE e.guild_id = sqlc.arg(guild_id)
    AND (e.message_id = sqlc.arg(id)::bigint OR e.post_message_id = sqlc.arg(id)::bigint OR e.count_message_id = sqlc.arg(id)::bigint);

-- name: GetStarboardMessageFlags :one
SELECT * FROM starboard_message_flags
WHERE guild_id = sqlc.arg(guild_id) AND message_id = sqlc.arg(message_id);

-- name: CountStarboardEntriesByAuthor :one
SELECT count(*) FROM starboard_entries WHERE author_id = sqlc.arg(author_id);

-- name: DeleteStarboardEntriesByAuthor :execrows
DELETE FROM starboard_entries WHERE author_id = sqlc.arg(author_id);

-- name: CountStarboardGuild :one
SELECT
    (SELECT count(*) FROM starboard_settings s WHERE s.guild_id = sqlc.arg(guild_id))::bigint AS settings,
    (SELECT count(*) FROM starboard_emojis m WHERE m.guild_id = sqlc.arg(guild_id))::bigint AS emojis,
    (SELECT count(*) FROM starboard_tiers t WHERE t.guild_id = sqlc.arg(guild_id))::bigint AS tiers,
    (SELECT count(*) FROM starboard_entries e WHERE e.guild_id = sqlc.arg(guild_id))::bigint AS entries,
    (SELECT count(*) FROM starboard_message_flags f WHERE f.guild_id = sqlc.arg(guild_id))::bigint AS flags;

-- name: DeleteStarboardGuildSettings :execrows
DELETE FROM starboard_settings WHERE guild_id = sqlc.arg(guild_id);

-- name: DeleteStarboardGuildEmojis :execrows
DELETE FROM starboard_emojis WHERE guild_id = sqlc.arg(guild_id);

-- name: DeleteStarboardGuildTiers :execrows
DELETE FROM starboard_tiers WHERE guild_id = sqlc.arg(guild_id);

-- name: DeleteStarboardGuildMessageFlags :execrows
DELETE FROM starboard_message_flags WHERE guild_id = sqlc.arg(guild_id);

-- name: DeleteStarboardGuildEntries :execrows
DELETE FROM starboard_entries WHERE guild_id = sqlc.arg(guild_id);
