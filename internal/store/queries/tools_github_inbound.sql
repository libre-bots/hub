-- name: GetGitHubConnectionForDelivery :one
SELECT c.id, c.secret, c.filters, c.status
FROM tools_github_connections c
JOIN guilds g ON g.bot = sqlc.arg(bot) AND g.guild_id = c.guild_id AND g.left_at IS NULL
WHERE c.id = sqlc.arg(id);

-- name: LockGitHubConnectionSecret :one
SELECT secret FROM tools_github_connections WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: GitHubDeliveryExists :one
SELECT EXISTS (
    SELECT 1 FROM tools_github_deliveries
    WHERE connection_id = sqlc.arg(connection_id) AND delivery_id = sqlc.arg(delivery_id)
);

-- name: InsertGitHubDelivery :execrows
INSERT INTO tools_github_deliveries (connection_id, delivery_id, received_at)
VALUES (sqlc.arg(connection_id), sqlc.arg(delivery_id), sqlc.arg(now))
ON CONFLICT (connection_id, delivery_id) DO NOTHING;

-- name: TouchGitHubConnection :exec
UPDATE tools_github_connections SET last_delivery_at = sqlc.arg(now)::timestamptz WHERE id = sqlc.arg(id);

-- name: SetGitHubConnectionTarget :exec
UPDATE tools_github_connections SET
    target_kind = sqlc.arg(target_kind),
    target = sqlc.arg(target),
    status = CASE WHEN status = 'paused' THEN status ELSE 'active' END::tools_github_status,
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: QueueGitHubMessage :exec
INSERT INTO tools_github_queue (connection_id, message, created_at, next_attempt_at)
VALUES (sqlc.arg(connection_id), sqlc.arg(message), sqlc.arg(now), sqlc.arg(now));

-- name: ClaimGitHubMessage :one
WITH due AS MATERIALIZED (
    SELECT q.id FROM tools_github_queue q
    JOIN tools_github_connections c ON c.id = q.connection_id AND c.status <> 'paused'
    JOIN guilds g ON g.bot = sqlc.arg(bot) AND g.guild_id = c.guild_id AND g.left_at IS NULL
    WHERE q.next_attempt_at <= sqlc.arg(now)::timestamptz
        AND (q.claimed_until IS NULL OR q.claimed_until <= sqlc.arg(now)::timestamptz)
        AND q.created_at > sqlc.arg(expired_before)::timestamptz
        AND NOT EXISTS (
            SELECT 1 FROM tools_github_queue o
            WHERE o.connection_id = q.connection_id AND o.id < q.id
        )
    ORDER BY q.next_attempt_at, q.id
    LIMIT 1
    FOR UPDATE OF q SKIP LOCKED
), claimed AS (
    UPDATE tools_github_queue q SET claimed_until = sqlc.arg(lease_until)::timestamptz
    FROM due WHERE q.id = due.id
    RETURNING q.id, q.connection_id, q.message, q.attempts
)
SELECT cl.id, cl.connection_id, cl.message, cl.attempts, c.webhook_id, c.webhook_token, c.webhook_revision
FROM claimed cl
JOIN tools_github_connections c ON c.id = cl.connection_id;

-- name: DeleteGitHubMessage :exec
DELETE FROM tools_github_queue WHERE id = sqlc.arg(id);

-- name: RetryGitHubMessage :exec
UPDATE tools_github_queue SET
    claimed_until = NULL,
    next_attempt_at = sqlc.arg(next_attempt_at),
    attempts = attempts + sqlc.arg(failed)::int
WHERE id = sqlc.arg(id);

-- name: PauseGitHubConnection :many
WITH paused AS (
    UPDATE tools_github_connections c SET
        status = 'paused',
        pause_reason = sqlc.arg(kind)::tools_github_problem_kind,
        updated_at = sqlc.arg(now)
    WHERE c.id = sqlc.arg(connection_id) AND c.webhook_revision = sqlc.arg(webhook_revision) AND c.status <> 'paused'
    RETURNING c.id AS connection_id, c.channel_id, c.guild_id
), recorded AS (
    INSERT INTO tools_github_problems (connection_id, channel_id, kind, created_at)
    SELECT paused.connection_id, paused.channel_id, sqlc.arg(kind), sqlc.arg(now) FROM paused
    RETURNING connection_id
)
SELECT paused.guild_id FROM paused JOIN recorded ON recorded.connection_id = paused.connection_id;

-- name: DeleteExpiredGitHubMessages :execrows
DELETE FROM tools_github_queue WHERE created_at <= sqlc.arg(expired_before);

-- name: DeleteOldGitHubDeliveries :execrows
DELETE FROM tools_github_deliveries WHERE received_at <= sqlc.arg(before);
