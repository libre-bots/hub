package entries_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestMain(m *testing.M) {
	testkit.Main(m)
}

const (
	testGuild   = 1 << 22
	testChannel = 20
	testAuthor  = 30
	testBoard   = 100
	otherBoard  = 101
)

var allShards = &hubv1.ShardSet{ShardIds: []uint32{0}, ShardCount: 1}

type storedEntry struct {
	State          string
	Upvotes        int32
	Downvotes      int32
	BoardChannel   *int64
	PostChannel    *int64
	PostMessage    *int64
	CountMessage   *int64
	ClaimToken     *int64
	ClaimedAt      *time.Time
	OriginalDelete bool
	FirstPostedAt  *time.Time
	UpdatedAt      time.Time
}

func setup(t *testing.T) (starboardv1.EntryServiceClient, *testkit.Env) {
	t.Helper()
	env := testkit.New(t, testkit.WithServerSetup(starboard.Register))
	join(t, env, testGuild)
	return starboardv1.NewEntryServiceClient(env.Conn(t, starboard.Bot)), env
}

func join(t *testing.T, env *testkit.Env, guilds ...uint64) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot))
	for _, guild := range guilds {
		_, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: guild})
		require.NoError(t, err)
	}
}

func requireReason(t *testing.T, err error, want hubv1.Reason) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, status.Code(err), err)
	require.Equal(t, want, server.ReasonOf(err), err)
}

func stored(t *testing.T, env *testkit.Env, message uint64) *storedEntry {
	t.Helper()
	var e storedEntry
	err := env.Pool.QueryRow(context.Background(), `
		SELECT state, upvotes, downvotes, board_channel_id, post_channel_id, post_message_id, count_message_id,
			claim_token, claimed_at, original_deleted, first_posted_at, updated_at
		FROM starboard_entries WHERE guild_id = $1 AND message_id = $2`, int64(testGuild), int64(message)).
		Scan(&e.State, &e.Upvotes, &e.Downvotes, &e.BoardChannel, &e.PostChannel, &e.PostMessage, &e.CountMessage,
			&e.ClaimToken, &e.ClaimedAt, &e.OriginalDelete, &e.FirstPostedAt, &e.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil
	}
	require.NoError(t, err)
	return &e
}

func setFlags(t *testing.T, env *testkit.Env, message uint64, locked, frozen, trashed bool) {
	t.Helper()
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_message_flags (guild_id, message_id, locked, frozen, trashed, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (guild_id, message_id) DO UPDATE SET locked = $3, frozen = $4, trashed = $5`,
		int64(testGuild), int64(message), locked, frozen, trashed, env.Clock.Now())
	require.NoError(t, err)
}

func stars(message uint64, up, down uint32) *starboardv1.ReportStarsRequest {
	return &starboardv1.ReportStarsRequest{
		GuildId: testGuild, ChannelId: testChannel, MessageId: message, AuthorId: testAuthor,
		Upvotes: up, Downvotes: down, BoardChannelId: testBoard, Required: 3, RemoveAt: 2,
	}
}

func report(t *testing.T, c starboardv1.EntryServiceClient, req *starboardv1.ReportStarsRequest) *starboardv1.ReportStarsResponse {
	t.Helper()
	resp, err := c.ReportStars(context.Background(), req)
	require.NoError(t, err)
	return resp
}

func postOf(message uint64) *starboardv1.Post {
	return &starboardv1.Post{ChannelId: testBoard, MessageId: message + 5000}
}

func confirm(t *testing.T, c starboardv1.EntryServiceClient, message, token uint64, post *starboardv1.Post) *starboardv1.ConfirmPostResponse {
	t.Helper()
	resp, err := c.ConfirmPost(context.Background(), &starboardv1.ConfirmPostRequest{
		GuildId: testGuild, MessageId: message, ClaimToken: token, Post: post,
	})
	require.NoError(t, err)
	return resp
}

func claim(t *testing.T, c starboardv1.EntryServiceClient, message uint64) uint64 {
	t.Helper()
	resp := report(t, c, stars(message, 3, 0))
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	return resp.ClaimToken
}

func post(t *testing.T, c starboardv1.EntryServiceClient, message uint64) {
	t.Helper()
	require.True(t, confirm(t, c, message, claim(t, c, message), postOf(message)).Kept)
}

func removeEntry(t *testing.T, c starboardv1.EntryServiceClient, message uint64, deletePost bool) *starboardv1.RemoveEntryResponse {
	t.Helper()
	resp, err := c.RemoveEntry(context.Background(), &starboardv1.RemoveEntryRequest{GuildId: testGuild, MessageId: message, DeletePost: deletePost})
	require.NoError(t, err)
	return resp
}

func markRemoved(t *testing.T, c starboardv1.EntryServiceClient, id uint64, action starboardv1.OnPostDeleted) *starboardv1.MarkPostRemovedResponse {
	t.Helper()
	resp, err := c.MarkPostRemoved(context.Background(), &starboardv1.MarkPostRemovedRequest{GuildId: testGuild, MessageId: id, OnPostDeleted: action})
	require.NoError(t, err)
	return resp
}

func storedFlags(t *testing.T, env *testkit.Env, message uint64) (frozen, trashed, exists bool) {
	t.Helper()
	err := env.Pool.QueryRow(context.Background(),
		`SELECT frozen, trashed FROM starboard_message_flags WHERE guild_id = $1 AND message_id = $2`,
		int64(testGuild), int64(message)).Scan(&frozen, &trashed)
	if err == pgx.ErrNoRows {
		return false, false, false
	}
	require.NoError(t, err)
	return frozen, trashed, true
}

func postForward(t *testing.T, c starboardv1.EntryServiceClient, message uint64) {
	t.Helper()
	p := postOf(message)
	p.CountMessageId = message + 9000
	require.True(t, confirm(t, c, message, claim(t, c, message), p).Kept)
}

func waitForACallBlockedOnALock(t *testing.T, env *testkit.Env) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting bool
		err := env.Pool.QueryRow(context.Background(), `
			SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND pid <> pg_backend_pid())`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 20*time.Millisecond)
}

type queuedMessage struct {
	Channel     int64
	Message     int64
	HandedOutAt *time.Time
}

func queue(t *testing.T, env *testkit.Env, guild, channel, message uint64, handedOut *time.Time) {
	t.Helper()
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_post_deletions (guild_id, channel_id, message_id, created_at, handed_out_at)
		VALUES ($1, $2, $3, $4, $5)`,
		int64(guild), int64(channel), int64(message), env.Clock.Now(), handedOut)
	require.NoError(t, err)
}

func queued(t *testing.T, env *testkit.Env, guild uint64) []queuedMessage {
	t.Helper()
	rows, err := env.Pool.Query(context.Background(), `
		SELECT channel_id, message_id, handed_out_at FROM starboard_post_deletions
		WHERE guild_id = $1 ORDER BY message_id`, int64(guild))
	require.NoError(t, err)
	defer rows.Close()
	var out []queuedMessage
	for rows.Next() {
		var m queuedMessage
		require.NoError(t, rows.Scan(&m.Channel, &m.Message, &m.HandedOutAt))
		out = append(out, m)
	}
	require.NoError(t, rows.Err())
	return out
}

func take(t *testing.T, c starboardv1.EntryServiceClient, set *hubv1.ShardSet) []*starboardv1.PostToDelete {
	t.Helper()
	resp, err := c.TakePostsToDelete(context.Background(), &starboardv1.TakePostsToDeleteRequest{Shards: set})
	require.NoError(t, err)
	return resp.Posts
}

func setBoard(t *testing.T, env *testkit.Env, guild uint64, enabled bool, channel *int64) {
	t.Helper()
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_settings (guild_id, enabled, channel_id, updated_at) VALUES ($1, $2, $3, $4)`,
		int64(guild), enabled, channel, env.Clock.Now())
	require.NoError(t, err)
}

func insertPosted(t *testing.T, env *testkit.Env, guild, message uint64, upvotes int32) {
	t.Helper()
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_entries (guild_id, message_id, channel_id, author_id, upvotes, board_channel_id,
			post_channel_id, post_message_id, state, first_posted_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6, $7, 'posted', $8, $8, $8)`,
		int64(guild), int64(message), int64(testChannel), int64(testAuthor), upvotes, int64(testBoard), int64(postOf(message).MessageId),
		env.Clock.Now())
	require.NoError(t, err)
}

func figures(t *testing.T, c starboardv1.EntryServiceClient) *starboardv1.GetFiguresResponse {
	t.Helper()
	resp, err := c.GetFigures(context.Background(), &starboardv1.GetFiguresRequest{})
	require.NoError(t, err)
	return resp
}
