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
