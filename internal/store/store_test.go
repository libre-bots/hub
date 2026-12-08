package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/libre-bots/hub/internal/store"
	"github.com/libre-bots/hub/internal/testkit"
)

func columns(t *testing.T, pool *pgxpool.Pool, table string) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT column_name FROM information_schema.columns
		 WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position`, table)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

func TestMigrateCreatesTables(t *testing.T) {
	pool := testkit.NewPool(t)
	require.Equal(t,
		[]string{"bot", "guild_id", "locale", "member_count", "counted_at", "joined_at", "left_at"},
		columns(t, pool, "guilds"))
	require.Equal(t, []string{"bot", "user_id", "requested_at"}, columns(t, pool, "deletion_requests"))
	require.Equal(t, []string{"day", "scope", "guild_count", "member_count"}, columns(t, pool, "stats_daily"))
}

func TestMigrateTwiceChangesNothing(t *testing.T) {
	pool := testkit.NewPool(t)
	require.NoError(t, store.Migrate(context.Background(), pool))
}

func TestMigrateRefusesADatabaseFromANewerHub(t *testing.T) {
	pool := testkit.NewPool(t)
	ctx := context.Background()
	_, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, true)`)
	require.NoError(t, err)

	err = store.Migrate(ctx, pool)
	require.ErrorContains(t, err, "newer hub")
	require.ErrorContains(t, err, "9999")
}

func TestStarboardTablesExist(t *testing.T) {
	ctx := context.Background()
	pool := testkit.NewPool(t)
	for _, table := range []string{
		"starboard_settings", "starboard_emojis", "starboard_tiers", "starboard_entries", "starboard_message_flags",
		"starboard_post_deletions",
	} {
		require.NotEmpty(t, columns(t, pool, table), table)
	}

	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := pool.Exec(ctx, `INSERT INTO starboard_settings (guild_id, updated_at) VALUES (1, $1)`, at)
	require.NoError(t, err)
	var (
		enabled, selfStars, filterBots, syncEdits, syncDeletes, mentionAuthor, showAvatar, showReply bool
		reupload, linksAsText                                                                        bool
		channelID                                                                                    *int64
		removeAt                                                                                     *int
		required, maxContent, maxImages, maxEmbeds                                                   int
		reactOnPost, onPostDeleted, nameStyle, jumpLink, postStyle                                   string
	)
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT enabled, channel_id, required, remove_at, self_stars, filter_bots, react_on_post, sync_edits,
		        sync_deletes, on_post_deleted, name_style, mention_author, show_avatar, show_reply,
		        reupload_attachments, jump_link, links_as_text, post_style, max_content, max_images, max_embeds
		 FROM starboard_settings WHERE guild_id = 1`).Scan(
		&enabled, &channelID, &required, &removeAt, &selfStars, &filterBots, &reactOnPost, &syncEdits,
		&syncDeletes, &onPostDeleted, &nameStyle, &mentionAuthor, &showAvatar, &showReply,
		&reupload, &jumpLink, &linksAsText, &postStyle, &maxContent, &maxImages, &maxEmbeds))
	require.False(t, enabled)
	require.Nil(t, channelID)
	require.Equal(t, 3, required)
	require.Nil(t, removeAt)
	require.False(t, selfStars)
	require.False(t, filterBots)
	require.Equal(t, "upvote", reactOnPost)
	require.True(t, syncEdits)
	require.True(t, syncDeletes)
	require.Equal(t, "freeze", onPostDeleted)
	require.Equal(t, "display_name", nameStyle)
	require.False(t, mentionAuthor)
	require.True(t, showAvatar)
	require.True(t, showReply)
	require.False(t, reupload)
	require.Equal(t, "mention", jumpLink)
	require.False(t, linksAsText)
	require.Equal(t, "copy", postStyle)
	require.Equal(t, 1000, maxContent)
	require.Equal(t, 4, maxImages)
	require.Equal(t, 4, maxEmbeds)

	_, err = pool.Exec(ctx,
		`INSERT INTO starboard_emojis (guild_id, scope, position, unicode, custom_id, kind)
		 VALUES (1, 0, 0, '⭐', 5, 'up')`)
	require.Error(t, err)

	_, err = pool.Exec(ctx, `INSERT INTO starboard_settings (guild_id, updated_at, required) VALUES (2, $1, 0)`, at)
	require.ErrorContains(t, err, "SQLSTATE 23514")

	for _, row := range []string{
		`'claimed', NULL, $1, NULL, NULL`,
		`'claimed', 7, NULL, NULL, NULL`,
		`'posted', NULL, NULL, NULL, 50`,
		`'posted', NULL, NULL, 40, NULL`,
	} {
		_, err = pool.Exec(ctx, `
			INSERT INTO starboard_entries (guild_id, message_id, channel_id, author_id, created_at, updated_at,
				state, claim_token, claimed_at, post_channel_id, post_message_id)
			VALUES (1, 1, 20, 30, $1, $1, `+row+`)`, at)
		require.ErrorContains(t, err, "SQLSTATE 23514", row)
	}
}

func TestStarboardEnumTypes(t *testing.T) {
	pool := testkit.NewPool(t)
	for name, want := range map[string][]string{
		"starboard_react_on_post":   {"none", "upvote", "upvote_downvote"},
		"starboard_on_post_deleted": {"nothing", "repost", "freeze", "trash"},
		"starboard_name_style":      {"nickname", "display_name", "username"},
		"starboard_jump_link":       {"button", "link", "mention"},
		"starboard_post_style":      {"copy", "forward"},
		"starboard_emoji_kind":      {"up", "down"},
		"starboard_entry_state":     {"claimed", "posted", "off"},
	} {
		var got []string
		require.NoError(t, pool.QueryRow(context.Background(),
			`SELECT enum_range(NULL::`+name+`)::text[]`).Scan(&got), name)
		require.Equal(t, want, got, name)
	}
}

func TestToolsGitHubTablesExist(t *testing.T) {
	ctx := context.Background()
	pool := testkit.NewPool(t)
	require.Equal(t, []string{
		"id", "guild_id", "channel_id", "webhook_id", "webhook_token", "webhook_revision", "secret", "target_kind", "target", "filters",
		"status", "pause_reason", "created_at", "updated_at", "last_delivery_at",
	}, columns(t, pool, "tools_github_connections"))
	require.Equal(t, []string{"connection_id", "delivery_id", "received_at"}, columns(t, pool, "tools_github_deliveries"))
	require.Equal(t, []string{"id", "connection_id", "message", "attempts", "created_at", "next_attempt_at", "claimed_until"},
		columns(t, pool, "tools_github_queue"))
	require.Equal(t, []string{"id", "connection_id", "channel_id", "kind", "created_at"}, columns(t, pool, "tools_github_problems"))

	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	insert := func(id, extra, values string) error {
		_, err := pool.Exec(ctx, `
			INSERT INTO tools_github_connections (id, guild_id, channel_id, webhook_id, webhook_token, secret, filters,
				created_at, updated_at`+extra+`)
			VALUES ($1, 1, 2, 3, '\x00', '\x00', '{}', $2, $2`+values+`)`, id, at)
		return err
	}
	require.ErrorContains(t, insert("a", ", status", ", 'paused'"), "SQLSTATE 23514")
	require.ErrorContains(t, insert("a", ", pause_reason", ", 'webhook_gone'"), "SQLSTATE 23514")
	require.ErrorContains(t, insert("a", ", target", ", 'x/y'"), "SQLSTATE 23514")
	require.NoError(t, insert("a", "", ""))

	_, err := pool.Exec(ctx, `INSERT INTO tools_github_queue (connection_id, message, created_at, next_attempt_at) VALUES ('a', '{}', $1, $1)`, at)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO tools_github_problems (connection_id, channel_id, kind, created_at) VALUES ('a', 2, 'webhook_gone', $1)`, at)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO tools_github_deliveries (connection_id, delivery_id, received_at) VALUES ('a', 'd', $1)`, at)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO tools_github_queue (connection_id, message, created_at, next_attempt_at) VALUES ('b', '{}', $1, $1)`, at)
	require.ErrorContains(t, err, "SQLSTATE 23503")

	_, err = pool.Exec(ctx, `DELETE FROM tools_github_connections WHERE id = 'a'`)
	require.NoError(t, err)
	var left int
	require.NoError(t, pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM tools_github_queue) + (SELECT count(*) FROM tools_github_problems)
		+ (SELECT count(*) FROM tools_github_deliveries)`).Scan(&left))
	require.Zero(t, left)
}

func TestConcurrentMigrationsWaitForEachOther(t *testing.T) {
	ctx := context.Background()
	pool := testkit.NewPool(t)
	_, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
	require.NoError(t, err)

	errs := make(chan error, 3)
	for range 3 {
		go func() { errs <- store.Migrate(ctx, pool) }()
	}
	for range 3 {
		require.NoError(t, <-errs)
	}
	require.NotEmpty(t, columns(t, pool, "tools_github_connections"))
}
