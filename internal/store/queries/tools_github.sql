-- name: InsertGitHubConnection :one
INSERT INTO tools_github_connections (
    id, guild_id, channel_id, webhook_id, webhook_token, secret, filters, created_at, updated_at
)
VALUES (
    sqlc.arg(id), sqlc.arg(guild_id), sqlc.arg(channel_id), sqlc.arg(webhook_id), sqlc.arg(webhook_token),
    sqlc.arg(secret), sqlc.arg(filters), sqlc.arg(now), sqlc.arg(now)
)
RETURNING *;

-- name: ListGitHubConnections :many
SELECT * FROM tools_github_connections
WHERE guild_id = sqlc.arg(guild_id)
ORDER BY created_at, id;

-- name: LockGitHubConnection :one
SELECT * FROM tools_github_connections
WHERE guild_id = sqlc.arg(guild_id) AND id = sqlc.arg(id)
FOR UPDATE;

-- name: SetGitHubConnectionWebhook :one
UPDATE tools_github_connections SET
    channel_id = sqlc.arg(channel_id),
    webhook_id = sqlc.arg(webhook_id),
    webhook_token = sqlc.arg(webhook_token),
    webhook_revision = webhook_revision + 1,
    status = CASE WHEN target IS NULL THEN 'waiting_for_ping' ELSE 'active' END::tools_github_status,
    pause_reason = NULL,
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteGitHubProblemsOfConnection :exec
DELETE FROM tools_github_problems WHERE connection_id = sqlc.arg(connection_id);

-- name: SetGitHubConnectionFilters :one
UPDATE tools_github_connections SET filters = sqlc.arg(filters), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetGitHubConnectionSecret :one
UPDATE tools_github_connections SET secret = sqlc.arg(secret), updated_at = sqlc.arg(now)
WHERE guild_id = sqlc.arg(guild_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteGitHubConnection :one
DELETE FROM tools_github_connections
WHERE guild_id = sqlc.arg(guild_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: ListGitHubProblemsOnShards :many
SELECT p.id, p.connection_id, p.channel_id, p.kind, p.created_at, c.guild_id, c.target
FROM tools_github_problems p
JOIN tools_github_connections c ON c.id = p.connection_id
JOIN guilds g ON g.bot = sqlc.arg(bot) AND g.guild_id = c.guild_id AND g.left_at IS NULL
WHERE (c.guild_id >> 22) % sqlc.arg(shard_count)::bigint = ANY(sqlc.arg(shard_ids)::bigint[])
ORDER BY p.id;

-- name: DeleteGitHubProblem :exec
DELETE FROM tools_github_problems p
USING tools_github_connections c
WHERE p.id = sqlc.arg(id) AND c.id = p.connection_id AND c.guild_id = sqlc.arg(guild_id);
