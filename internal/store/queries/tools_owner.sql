-- name: CountGitHubConnectionsOfGuild :one
SELECT count(*) FROM tools_github_connections WHERE guild_id = sqlc.arg(guild_id);

-- name: DeleteGitHubConnectionsOfGuild :execrows
DELETE FROM tools_github_connections WHERE guild_id = sqlc.arg(guild_id);
