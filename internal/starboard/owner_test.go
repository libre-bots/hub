package starboard_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/hub/privacy"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/testkit"
)

const (
	testGuild   = 1 << 22
	testChannel = 20
	testAuthor  = 30
	testBoard   = 100
	otherAuthor = 31
)

func TestCountsExportsAndDeletesAPersonsEntries(t *testing.T) {
	_, c, env := setup(t)
	p := privacyClient(t, env)
	ctx := context.Background()
	post(t, c, 1)
	post(t, c, 2)
	require.True(t, confirm(t, c, 3, reportBy(t, c, testGuild, 3, otherAuthor), postOf(3)).Kept)
	setFlags(t, env, 1, false, true, false)

	counted, err := p.CountUserData(ctx, &hubv1.CountUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"starboard-entries": 2}, categories(counted.Categories))

	exported, err := p.ExportUserData(ctx, &hubv1.ExportUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	var got struct {
		Data struct {
			Entries []struct {
				MessageID string `json:"message_id"`
			} `json:"entries"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(exported.Json), &got))
	require.Len(t, got.Data.Entries, 2)
	require.Equal(t, "1", got.Data.Entries[0].MessageID)
	require.Equal(t, "2", got.Data.Entries[1].MessageID)

	deleted, err := p.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"starboard-entries": 2}, categories(deleted.Deleted))

	require.False(t, entryExists(t, env, 1))
	require.False(t, entryExists(t, env, 2))
	require.True(t, entryExists(t, env, 3))
	require.Equal(t, 1, rowCount(t, env, "starboard_message_flags", testGuild))
	posts := []queuedMessage{
		{Channel: testBoard, Message: int64(postOf(1).MessageId)},
		{Channel: testBoard, Message: int64(postOf(2).MessageId)},
	}
	require.Equal(t, posts, queued(t, env, testGuild))

	counted, err = p.CountUserData(ctx, &hubv1.CountUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Empty(t, counted.Categories)
	deleted, err = p.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Empty(t, deleted.Deleted)
	require.Equal(t, posts, queued(t, env, testGuild))
	exported, err = p.ExportUserData(ctx, &hubv1.ExportUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, dataOf(t, exported.Json))
}

func TestDeletingAPersonQueuesBothMessagesOfAForwardPost(t *testing.T) {
	_, c, env := setup(t)
	forward := postOf(1)
	forward.CountMessageId = 9001
	require.True(t, confirm(t, c, 1, claim(t, c, 1), forward).Kept)

	_, err := privacyClient(t, env).DeleteUserData(context.Background(), &hubv1.DeleteUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)

	require.Equal(t, []queuedMessage{
		{Channel: testBoard, Message: int64(forward.MessageId)},
		{Channel: testBoard, Message: int64(forward.CountMessageId)},
	}, queued(t, env, testGuild))
}

func TestDeletingAPersonQueuesNothingForEntriesWithoutAPost(t *testing.T) {
	_, c, env := setup(t)
	ctx := context.Background()
	post(t, c, 1)
	removed, err := c.MarkPostRemoved(ctx, &starboardv1.MarkPostRemovedRequest{
		GuildId: testGuild, MessageId: postOf(1).MessageId, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING,
	})
	require.NoError(t, err)
	require.Equal(t, starboardv1.EntryState_ENTRY_STATE_OFF, removed.Entry.State)
	token := claim(t, c, 2)

	deleted, err := privacyClient(t, env).DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"starboard-entries": 2}, categories(deleted.Deleted))
	require.Empty(t, queued(t, env, testGuild))

	require.False(t, confirm(t, c, 2, token, postOf(2)).Kept)
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.Equal(t, int64(postOf(2).MessageId), rows[0].Message)
}

func TestAPersonsPostsAreTakenByTheShardOfTheirGuild(t *testing.T) {
	_, c, env := setup(t)
	ctx := context.Background()
	post(t, c, 1)
	token := reportBy(t, c, gid(2), 2, testAuthor)
	confirmed, err := c.ConfirmPost(ctx, &starboardv1.ConfirmPostRequest{GuildId: gid(2), MessageId: 2, ClaimToken: token, Post: postOf(2)})
	require.NoError(t, err)
	require.True(t, confirmed.Kept)

	_, err = privacyClient(t, env).DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Len(t, queued(t, env, gid(2)), 1)

	taken, err := c.TakePostsToDelete(ctx, &starboardv1.TakePostsToDeleteRequest{Shards: &hubv1.ShardSet{ShardIds: []uint32{1}, ShardCount: 4}})
	require.NoError(t, err)
	require.Len(t, taken.Posts, 1)
	require.Equal(t, &starboardv1.PostToDelete{GuildId: testGuild, ChannelId: testBoard, MessageId: postOf(1).MessageId}, taken.Posts[0])
}

func TestExportIdsAreStrings(t *testing.T) {
	_, c, env := setup(t)
	p := privacyClient(t, env)
	const guild, channel, message uint64 = 1<<62 + 1<<22, 1<<60 + 3, 1<<61 + 7
	join(t, env, guild)
	req := stars(message, 4, 1)
	req.GuildId, req.ChannelId = guild, channel
	token := report(t, c, req).ClaimToken
	_, err := c.ConfirmPost(context.Background(), &starboardv1.ConfirmPostRequest{
		GuildId: guild, MessageId: message, ClaimToken: token,
		Post: &starboardv1.Post{ChannelId: testBoard, MessageId: 5000},
	})
	require.NoError(t, err)
	reportBy(t, c, guild, 9, testAuthor)

	exported, err := p.ExportUserData(context.Background(), &hubv1.ExportUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	created := env.Clock.Now().UTC().Format(time.RFC3339)
	require.JSONEq(t, `{"entries": [
		{"guild_id": "4611686018431582208", "channel_id": "20", "message_id": "9", "upvotes": 3, "downvotes": 0, "state": "claimed", "created_at": "`+created+`"},
		{"guild_id": "4611686018431582208", "channel_id": "1152921504606846979", "message_id": "2305843009213693959", "upvotes": 4, "downvotes": 1, "state": "posted", "posted_in": "100", "created_at": "`+created+`"}
	]}`, dataOf(t, exported.Json))
}

func TestCountsAndDeletesAGuild(t *testing.T) {
	cfg, c, env := setup(t)
	p := privacyClient(t, env)
	ctx := context.Background()
	for _, g := range []uint64{testGuild, gid(2)} {
		fillGuild(t, cfg, c, g)
		queue(t, env, g, 7000)
	}
	queue(t, env, testGuild, 7001)
	queue(t, env, testGuild, 7002)

	want := map[string]uint64{
		"starboard-settings": 1, "starboard-emojis": 2, "starboard-tiers": 2, "starboard-entries": 2, "starboard-message-flags": 1,
		"starboard-post-deletions": 3,
	}
	counted, err := p.CountGuildData(ctx, &hubv1.CountGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)
	require.Equal(t, want, categories(counted.Categories))

	deleted, err := p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)
	delete(want, "starboard-post-deletions")
	require.Equal(t, want, categories(deleted.Deleted))

	for _, table := range []string{"starboard_settings", "starboard_emojis", "starboard_tiers", "starboard_entries", "starboard_message_flags"} {
		require.Zero(t, rowCount(t, env, table, testGuild), table)
	}
	counted, err = p.CountGuildData(ctx, &hubv1.CountGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"starboard-post-deletions": 3}, categories(counted.Categories))

	want["starboard-post-deletions"] = 1
	counted, err = p.CountGuildData(ctx, &hubv1.CountGuildDataRequest{GuildId: gid(2)})
	require.NoError(t, err)
	require.Equal(t, want, categories(counted.Categories))

	deleted, err = p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)
	require.Empty(t, deleted.Deleted)
}

func TestDeletingAGuildLeavesTheBotThePostsItStillHasToDelete(t *testing.T) {
	_, c, env := setup(t)
	p := privacyClient(t, env)
	ctx := context.Background()
	post(t, c, 1)
	_, err := p.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)

	_, err = p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)

	taken, err := c.TakePostsToDelete(ctx, &starboardv1.TakePostsToDeleteRequest{Shards: &hubv1.ShardSet{ShardIds: []uint32{0}, ShardCount: 1}})
	require.NoError(t, err)
	require.Len(t, taken.Posts, 1)
	require.Equal(t, postOf(1).MessageId, taken.Posts[0].MessageId)
}

func TestTheCleanUpRemovesALeftGuildsStarboard(t *testing.T) {
	cfg, c, env := setup(t)
	ctx := context.Background()
	for _, g := range []uint64{testGuild, gid(2)} {
		fillGuild(t, cfg, c, g)
		queue(t, env, g, 7000)
	}
	_, err := hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot)).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: testGuild})
	require.NoError(t, err)
	env.Clock.Advance(31 * 24 * time.Hour)

	removed, err := privacy.RemoveLeftGuilds(ctx, env.Pool, env.Server.Owners(), env.Clock.Now())
	require.NoError(t, err)
	require.Equal(t, 1, removed)

	for _, table := range []string{"starboard_settings", "starboard_emojis", "starboard_tiers", "starboard_entries", "starboard_message_flags", "starboard_post_deletions"} {
		require.Zero(t, rowCount(t, env, table, testGuild), table)
	}
	require.Equal(t, 1, rowCount(t, env, "starboard_settings", gid(2)))
	require.Equal(t, 2, rowCount(t, env, "starboard_entries", gid(2)))
	require.Equal(t, 1, rowCount(t, env, "starboard_post_deletions", gid(2)))
}

func TestDeletingAGuildEndsItsConfigInTheWatch(t *testing.T) {
	cfg, _, env := setup(t)
	configure(t, cfg, gid(1), 5)
	stream := startWatch(t, cfg, &hubv1.ShardSet{ShardIds: []uint32{1}, ShardCount: 4})
	require.NotNil(t, receiveConfig(t, stream).Config)
	require.True(t, receiveConfig(t, stream).SnapshotDone)

	_, err := privacyClient(t, env).DeleteGuildData(context.Background(), &hubv1.DeleteGuildDataRequest{GuildId: gid(1)})
	require.NoError(t, err)

	resp := receiveConfig(t, stream)
	require.Nil(t, resp.Config)
	require.Equal(t, gid(1), resp.RemovedGuildId)
}

func TestDeletingAGuildWaitsForAConfigBeingCreated(t *testing.T) {
	_, _, env := setup(t)
	p := privacyClient(t, env)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	creation, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = creation.Rollback(ctx) }()
	q := sqlc.New(creation)
	require.NoError(t, q.LockStarboardConfig(ctx, testGuild))
	_, err = q.InsertStarboardDefaults(ctx, sqlc.InsertStarboardDefaultsParams{GuildID: testGuild, Now: env.Clock.Now()})
	require.NoError(t, err)

	deleted := make(chan *hubv1.DeleteGuildDataResponse, 1)
	go func() {
		resp, err := p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: testGuild})
		assert.NoError(t, err)
		deleted <- resp
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := env.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND wait_event = 'advisory'
				AND query LIKE '%LockStarboardConfig%')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	star := "⭐"
	err = q.InsertStarboardEmoji(ctx, sqlc.InsertStarboardEmojiParams{GuildID: testGuild, Unicode: &star, Kind: sqlc.StarboardEmojiKindUp})
	require.NoError(t, err)
	require.NoError(t, creation.Commit(ctx))

	resp := <-deleted
	require.NotNil(t, resp)
	require.Equal(t, map[string]uint64{"starboard-settings": 1, "starboard-emojis": 1}, categories(resp.Deleted))
	require.Zero(t, rowCount(t, env, "starboard_settings", testGuild))
	require.Zero(t, rowCount(t, env, "starboard_emojis", testGuild))
}

func TestDeletingAGuildRemovesFlagsWrittenWhileItWaits(t *testing.T) {
	_, c, env := setup(t)
	p := privacyClient(t, env)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	post(t, c, 1)
	post(t, c, 2)
	waitingOn := func(query string) {
		t.Helper()
		require.Eventually(t, func() bool {
			var waiting bool
			err := env.Pool.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type = 'Lock'
					AND query LIKE $1 AND pid <> pg_backend_pid())`, query).Scan(&waiting)
			return err == nil && waiting
		}, 10*time.Second, 20*time.Millisecond)
	}

	held, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, "SELECT 1 FROM starboard_entries WHERE guild_id = $1 AND message_id = 2 FOR UPDATE", int64(testGuild))
	require.NoError(t, err)

	deleted := make(chan *hubv1.DeleteGuildDataResponse, 1)
	go func() {
		resp, err := p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: testGuild})
		assert.NoError(t, err)
		deleted <- resp
	}()
	waitingOn("%DELETE FROM starboard_entries%")
	setFlags(t, env, 1, false, true, false)
	reported := make(chan error, 1)
	go func() {
		_, err := c.ReportStars(ctx, stars(1, 4, 0))
		reported <- err
	}()
	waitingOn("%FROM starboard_entries%FOR UPDATE%")
	require.NoError(t, held.Commit(ctx))

	require.NoError(t, <-reported)
	resp := <-deleted
	require.NotNil(t, resp)
	require.Equal(t, map[string]uint64{"starboard-entries": 2, "starboard-message-flags": 1}, categories(resp.Deleted))
	require.Zero(t, rowCount(t, env, "starboard_message_flags", testGuild))
	require.Zero(t, rowCount(t, env, "starboard_entries", testGuild))
}

func setup(t *testing.T) (starboardv1.ConfigServiceClient, starboardv1.EntryServiceClient, *testkit.Env) {
	t.Helper()
	env := testkit.New(t, testkit.WithServerSetup(starboard.Register))
	join(t, env, testGuild, gid(2))
	conn := env.Conn(t, starboard.Bot)
	return starboardv1.NewConfigServiceClient(conn), starboardv1.NewEntryServiceClient(conn), env
}

func join(t *testing.T, env *testkit.Env, guilds ...uint64) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot))
	for _, guild := range guilds {
		_, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: guild, MemberCount: 10})
		require.NoError(t, err)
	}
}

func privacyClient(t *testing.T, env *testkit.Env) hubv1.PrivacyServiceClient {
	t.Helper()
	return hubv1.NewPrivacyServiceClient(env.Conn(t, starboard.Bot))
}

func categories(in []*hubv1.CategoryCount) map[string]uint64 {
	out := map[string]uint64{}
	for _, c := range in {
		out[c.Category] = c.Count
	}
	return out
}

func rowCount(t *testing.T, env *testkit.Env, table string, guild uint64) int {
	t.Helper()
	var n int
	require.NoError(t, env.Pool.QueryRow(context.Background(),
		"SELECT count(*) FROM "+table+" WHERE guild_id = $1", int64(guild)).Scan(&n))
	return n
}

func entryExists(t *testing.T, env *testkit.Env, message uint64) bool {
	t.Helper()
	var exists bool
	require.NoError(t, env.Pool.QueryRow(context.Background(),
		"SELECT EXISTS (SELECT 1 FROM starboard_entries WHERE guild_id = $1 AND message_id = $2)",
		int64(testGuild), int64(message)).Scan(&exists))
	return exists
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

func reportBy(t *testing.T, c starboardv1.EntryServiceClient, guild, message, author uint64) uint64 {
	t.Helper()
	req := stars(message, 3, 0)
	req.GuildId, req.AuthorId = guild, author
	resp := report(t, c, req)
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	return resp.ClaimToken
}

func fillGuild(t *testing.T, cfg starboardv1.ConfigServiceClient, c starboardv1.EntryServiceClient, guild uint64) {
	t.Helper()
	ctx := context.Background()
	configure(t, cfg, guild, 5)
	_, err := cfg.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: guild, Emojis: []*starboardv1.BoardEmoji{up(unicode("a")), up(custom(9))}})
	require.NoError(t, err)
	_, err = cfg.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: guild, Tiers: []*starboardv1.Tier{{Threshold: 8, Emoji: unicode("z")}, {Threshold: 6, Emoji: unicode("y")}}})
	require.NoError(t, err)
	token := reportBy(t, c, guild, 1, testAuthor)
	reportBy(t, c, guild, 2, otherAuthor)
	_, err = c.ConfirmPost(ctx, &starboardv1.ConfirmPostRequest{GuildId: guild, MessageId: 1, ClaimToken: token, Post: postOf(1)})
	require.NoError(t, err)
	_, err = c.MarkPostRemoved(ctx, &starboardv1.MarkPostRemovedRequest{GuildId: guild, MessageId: postOf(1).MessageId, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE})
	require.NoError(t, err)
}

func configure(t *testing.T, c starboardv1.ConfigServiceClient, guild uint64, required uint32) {
	t.Helper()
	_, err := c.UpdateSettings(context.Background(), &starboardv1.UpdateSettingsRequest{
		Settings:   &starboardv1.Settings{GuildId: guild, Required: required},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"required"}},
	})
	require.NoError(t, err)
}

func startWatch(t *testing.T, c starboardv1.ConfigServiceClient, set *hubv1.ShardSet) starboardv1.ConfigService_WatchConfigClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	stream, err := c.WatchConfig(ctx, &starboardv1.WatchConfigRequest{Shards: set})
	require.NoError(t, err)
	_, err = stream.Header()
	require.NoError(t, err)
	return stream
}

func receiveConfig(t *testing.T, stream starboardv1.ConfigService_WatchConfigClient) *starboardv1.WatchConfigResponse {
	t.Helper()
	resp, err := stream.Recv()
	require.NoError(t, err)
	return resp
}

func gid(n uint64) uint64 { return n << 22 }

func unicode(s string) *starboardv1.Emoji {
	return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_Unicode{Unicode: s}}
}

func custom(id uint64) *starboardv1.Emoji {
	return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_CustomId{CustomId: id}}
}

func up(e *starboardv1.Emoji) *starboardv1.BoardEmoji {
	return &starboardv1.BoardEmoji{Emoji: e, Kind: starboardv1.EmojiKind_EMOJI_KIND_UP}
}

func dataOf(t *testing.T, envelope string) string {
	t.Helper()
	var e struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(envelope), &e))
	return string(e.Data)
}

type queuedMessage struct {
	Channel     int64
	Message     int64
	HandedOutAt *time.Time
}

func queue(t *testing.T, env *testkit.Env, guild, message uint64) {
	t.Helper()
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_post_deletions (guild_id, channel_id, message_id, created_at)
		VALUES ($1, $2, $3, $4)`, int64(guild), int64(testBoard), int64(message), env.Clock.Now())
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
