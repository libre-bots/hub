-- name: CountStarboardEntriesByAuthor :one
SELECT count(*) FROM starboard_entries WHERE author_id = sqlc.arg(author_id);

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

-- name: DeleteStarboardEntriesByAuthor :one
WITH deleted AS (
    DELETE FROM starboard_entries WHERE author_id = sqlc.arg(author_id)
    RETURNING guild_id, post_channel_id, post_message_id, count_message_id
), queued AS (
    INSERT INTO starboard_post_deletions (guild_id, channel_id, message_id, created_at)
    SELECT d.guild_id, d.post_channel_id, m.id, sqlc.arg(now)::timestamptz
    FROM deleted d, unnest(ARRAY[d.post_message_id, d.count_message_id]) AS m(id)
    WHERE d.post_channel_id IS NOT NULL AND m.id IS NOT NULL
    ON CONFLICT (guild_id, message_id) DO NOTHING
)
SELECT count(*) FROM deleted;

-- name: CountStarboardGuild :one
SELECT
    (SELECT count(*) FROM starboard_settings s WHERE s.guild_id = sqlc.arg(guild_id))::bigint AS settings,
    (SELECT count(*) FROM starboard_emojis m WHERE m.guild_id = sqlc.arg(guild_id))::bigint AS emojis,
    (SELECT count(*) FROM starboard_tiers t WHERE t.guild_id = sqlc.arg(guild_id))::bigint AS tiers,
    (SELECT count(*) FROM starboard_entries e WHERE e.guild_id = sqlc.arg(guild_id))::bigint AS entries,
    (SELECT count(*) FROM starboard_message_flags f WHERE f.guild_id = sqlc.arg(guild_id))::bigint AS flags,
    (SELECT count(*) FROM starboard_post_deletions d WHERE d.guild_id = sqlc.arg(guild_id))::bigint AS deletions;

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

-- name: DeleteStarboardGuildPostDeletions :execrows
DELETE FROM starboard_post_deletions d
WHERE d.guild_id = sqlc.arg(guild_id)
    AND NOT EXISTS (
        SELECT 1 FROM guilds g
        WHERE g.bot = sqlc.arg(bot) AND g.guild_id = d.guild_id AND g.left_at IS NULL
    );
