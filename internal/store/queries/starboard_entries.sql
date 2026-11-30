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
