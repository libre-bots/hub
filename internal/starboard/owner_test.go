package starboard_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/retention"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

const otherAuthor = 31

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

func reportBy(t *testing.T, c starboardv1.StarboardServiceClient, guild, message, author uint64) uint64 {
	t.Helper()
	req := stars(message, 3, 0)
	req.GuildId, req.AuthorId = guild, author
	resp := report(t, c, req)
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	return resp.ClaimToken
}

func fillGuild(t *testing.T, c starboardv1.StarboardServiceClient, guild uint64) {
	t.Helper()
	ctx := context.Background()
	configure(t, c, guild, 5)
	_, err := c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: guild, Emojis: []*starboardv1.BoardEmoji{up(unicode("a")), up(custom(9))}})
	require.NoError(t, err)
	_, err = c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: guild, Tiers: []*starboardv1.Tier{{Threshold: 8, Emoji: unicode("z")}, {Threshold: 6, Emoji: unicode("y")}}})
	require.NoError(t, err)
	token := reportBy(t, c, guild, 1, testAuthor)
	reportBy(t, c, guild, 2, otherAuthor)
	_, err = c.ConfirmPost(ctx, &starboardv1.ConfirmPostRequest{GuildId: guild, MessageId: 1, ClaimToken: token, Post: postOf(1)})
	require.NoError(t, err)
	_, err = c.MarkPostRemoved(ctx, &starboardv1.MarkPostRemovedRequest{GuildId: guild, MessageId: postOf(1).MessageId, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE})
	require.NoError(t, err)
}

func TestCountsExportsAndDeletesAPersonsEntries(t *testing.T) {
	c, env := setup(t)
	p := privacyClient(t, env)
	ctx := context.Background()
	post(t, c, 1)
	post(t, c, 2)
	reportBy(t, c, testGuild, 3, otherAuthor)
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

	require.Nil(t, stored(t, env, 1))
	require.Nil(t, stored(t, env, 2))
	require.NotNil(t, stored(t, env, 3))
	require.Equal(t, 1, rowCount(t, env, "starboard_message_flags", testGuild))

	counted, err = p.CountUserData(ctx, &hubv1.CountUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Empty(t, counted.Categories)
	deleted, err = p.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.Empty(t, deleted.Deleted)
	exported, err = p.ExportUserData(ctx, &hubv1.ExportUserDataRequest{UserId: testAuthor})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, dataOf(t, exported.Json))
}

func dataOf(t *testing.T, envelope string) string {
	t.Helper()
	var e struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(envelope), &e))
	return string(e.Data)
}

func TestExportIdsAreStrings(t *testing.T) {
	c, env := setup(t)
	p := privacyClient(t, env)
	const guild, channel, message uint64 = 1<<62 + 1<<22, 1<<60 + 3, 1<<61 + 7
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
	c, env := setup(t)
	p := privacyClient(t, env)
	ctx := context.Background()
	for _, g := range []uint64{testGuild, gid(2)} {
		fillGuild(t, c, g)
	}

	want := map[string]uint64{
		"starboard-settings": 1, "starboard-emojis": 2, "starboard-tiers": 2, "starboard-entries": 2, "starboard-message-flags": 1,
	}
	counted, err := p.CountGuildData(ctx, &hubv1.CountGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)
	require.Equal(t, want, categories(counted.Categories))

	deleted, err := p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)
	require.Equal(t, want, categories(deleted.Deleted))

	for _, table := range []string{"starboard_settings", "starboard_emojis", "starboard_tiers", "starboard_entries", "starboard_message_flags"} {
		require.Zero(t, rowCount(t, env, table, testGuild), table)
	}
	counted, err = p.CountGuildData(ctx, &hubv1.CountGuildDataRequest{GuildId: gid(2)})
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"starboard-settings": 1, "starboard-emojis": 2, "starboard-tiers": 2, "starboard-entries": 2, "starboard-message-flags": 1}, categories(counted.Categories))

	deleted, err = p.DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: testGuild})
	require.NoError(t, err)
	require.Empty(t, deleted.Deleted)
}

func TestTheCleanUpRemovesALeftGuildsStarboard(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	guilds := hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot))
	for _, g := range []uint64{testGuild, gid(2)} {
		fillGuild(t, c, g)
		_, err := guilds.GuildJoined(ctx, &hubv1.GuildJoinedRequest{GuildId: g, MemberCount: 10})
		require.NoError(t, err)
	}
	_, err := guilds.GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: testGuild})
	require.NoError(t, err)
	env.Clock.Advance(31 * 24 * time.Hour)

	removed, err := retention.Run(ctx, env.Pool, env.Server.Owners(), env.Clock.Now())
	require.NoError(t, err)
	require.Equal(t, 1, removed)

	for _, table := range []string{"starboard_settings", "starboard_emojis", "starboard_tiers", "starboard_entries", "starboard_message_flags"} {
		require.Zero(t, rowCount(t, env, table, testGuild), table)
	}
	require.Equal(t, 1, rowCount(t, env, "starboard_settings", gid(2)))
	require.Equal(t, 2, rowCount(t, env, "starboard_entries", gid(2)))
}

func TestDeletingAGuildEndsItsConfigInTheWatch(t *testing.T) {
	c, env := setup(t)
	configure(t, c, gid(1), 5)
	stream := startWatch(t, c, shardSet(4, 1))
	require.NotNil(t, receiveConfig(t, stream).Config)
	require.True(t, receiveConfig(t, stream).SnapshotDone)

	_, err := privacyClient(t, env).DeleteGuildData(context.Background(), &hubv1.DeleteGuildDataRequest{GuildId: gid(1)})
	require.NoError(t, err)

	resp := receiveConfig(t, stream)
	require.Nil(t, resp.Config)
	require.Equal(t, gid(1), resp.RemovedGuildId)
}

func TestDeletingAGuildRemovesFlagsWrittenWhileItWaits(t *testing.T) {
	c, env := setup(t)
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
