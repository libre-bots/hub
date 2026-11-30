package guilds_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestSyncMarksMissingGuildsAsLeft(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	for _, g := range []uint64{gid(2), gid(4), gid(3)} {
		join(t, c, g, "en-US", 1)
	}
	resp, err := c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
		Shards: shards(2, 0),
		Guilds: []*hubv1.SyncedGuild{
			{GuildId: gid(2), MemberCount: 5},
			{GuildId: gid(6), MemberCount: 7, PreferredLocale: "fr"},
		},
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, resp.Joined)
	require.EqualValues(t, 1, resp.Left)
	require.Nil(t, loadRow(t, env, "alpha", gid(2)).leftAt)
	require.EqualValues(t, 5, loadRow(t, env, "alpha", gid(2)).memberCount)
	require.NotNil(t, loadRow(t, env, "alpha", gid(4)).leftAt)
	require.Nil(t, loadRow(t, env, "alpha", gid(3)).leftAt)
	require.Equal(t, "fr", loadRow(t, env, "alpha", gid(6)).locale)
}

func TestSyncDoesNotTouchOtherBots(t *testing.T) {
	env := testkit.New(t)
	join(t, client(t, env, "beta"), gid(2), "en-US", 1)
	_, err := client(t, env, "alpha").SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{Shards: shards(1, 0)})
	require.NoError(t, err)
	require.Nil(t, loadRow(t, env, "beta", gid(2)).leftAt)
}

func TestSyncRejectsGuildOnForeignShard(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	_, err := c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
		Shards: shards(2, 0),
		Guilds: []*hubv1.SyncedGuild{{GuildId: gid(2)}, {GuildId: gid(3)}},
	})
	requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SHARDS)
	require.Equal(t, 0, countRows(t, env))
}

func TestSyncRejectsInvalidGuildBeforeWriting(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	_, err := c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
		Shards: shards(1, 0),
		Guilds: []*hubv1.SyncedGuild{
			{GuildId: gid(2)},
			{GuildId: 0},
		},
	})
	requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID)
	_, err = c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
		Shards: shards(1, 0),
		Guilds: []*hubv1.SyncedGuild{
			{GuildId: gid(2)},
			{GuildId: gid(4), PreferredLocale: "english"},
		},
	})
	requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_LOCALE)
	require.Equal(t, 0, countRows(t, env))
}

func TestSyncWithEmptyListThenRestore(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "de", 1)
	join(t, c, gid(3), "en-US", 1)

	resp, err := c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{Shards: shards(2, 0, 1)})
	require.NoError(t, err)
	require.EqualValues(t, 2, resp.Left)
	require.EqualValues(t, 0, resp.Joined)

	resp, err = c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{Shards: shards(2, 0, 1)})
	require.NoError(t, err)
	require.EqualValues(t, 0, resp.Left)

	env.Clock.Advance(time.Hour)
	resp, err = c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
		Shards: shards(2, 0, 1),
		Guilds: []*hubv1.SyncedGuild{{GuildId: gid(2), PreferredLocale: "fr"}, {GuildId: gid(3)}},
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, resp.Joined)
	require.EqualValues(t, 0, resp.Left)
	for _, g := range []uint64{gid(2), gid(3)} {
		r := loadRow(t, env, "alpha", g)
		require.Nil(t, r.leftAt)
		require.Equal(t, env.Clock.Now(), r.joinedAt)
	}
	require.Equal(t, "de", loadRow(t, env, "alpha", gid(2)).locale)
}

func TestInvalidShards(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	bad := map[string]*hubv1.ShardSet{
		"zero count":  shards(0, 0),
		"id at count": shards(2, 2),
		"empty ids":   shards(2),
		"duplicates":  shards(2, 1, 1),
		"missing set": nil,
	}
	for name, set := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{Shards: set})
			requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SHARDS)

			stream, err := c.WatchGuildSettings(context.Background(), &hubv1.WatchGuildSettingsRequest{Shards: set})
			require.NoError(t, err)
			_, err = stream.Recv()
			requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SHARDS)
		})
	}
}

func TestSyncAcceptsUnsortedGuilds(t *testing.T) {
	env := testkit.New(t)
	resp, err := client(t, env, "alpha").SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
		Shards: shards(1, 0),
		Guilds: []*hubv1.SyncedGuild{{GuildId: gid(9)}, {GuildId: gid(3)}, {GuildId: gid(5)}},
	})
	require.NoError(t, err)
	require.EqualValues(t, 3, resp.Joined)
}

func TestMarkMissingWithNilSentListMarksAll(t *testing.T) {
	env := testkit.New(t)
	join(t, client(t, env, "alpha"), gid(2), "en-US", 1)
	n, err := sqlc.New(env.Pool).MarkMissingGuildsLeft(context.Background(), sqlc.MarkMissingGuildsLeftParams{
		Now: env.Clock.Now(), Bot: "alpha", ShardCount: 1, ShardIds: []int64{0},
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
}

func TestSyncGuildsWaitsForTheSyncLockOfTheSameBot(t *testing.T) {
	env := testkit.New(t)
	release := holdSyncLock(t, env, "alpha")
	done := syncAsync(client(t, env, "alpha"))

	select {
	case err := <-done:
		require.FailNow(t, "sync returned while the lock was held", "%v", err)
	case <-time.After(300 * time.Millisecond):
	}

	release()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		require.FailNow(t, "sync did not return after the lock was released")
	}
}

func TestSyncGuildsIgnoresTheSyncLockOfAnotherBot(t *testing.T) {
	env := testkit.New(t)
	holdSyncLock(t, env, "alpha")
	done := syncAsync(client(t, env, "beta"))

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		require.FailNow(t, "sync of another bot was blocked")
	}
}

func holdSyncLock(t *testing.T, env *testkit.Env, bot string) (release func()) {
	t.Helper()
	tx, err := env.Pool.Begin(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	require.NoError(t, sqlc.New(env.Pool).WithTx(tx).LockGuildSync(context.Background(), bot))
	return func() { require.NoError(t, tx.Commit(context.Background())) }
}

func syncAsync(c hubv1.GuildServiceClient) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
			Shards: shards(1, 0),
			Guilds: []*hubv1.SyncedGuild{{GuildId: gid(1), PreferredLocale: "en-US", MemberCount: 1}},
		})
		done <- err
	}()
	return done
}
