package hub_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/hub"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestRunRemovesGuildsGoneForThirtyDays(t *testing.T) {
	env, owner := retentionEnv(t)
	joinAlpha(t, env, gid(1))
	joinAlpha(t, env, gid(2))
	joinAlpha(t, env, gid(3))
	leaveAlpha(t, env, gid(1))
	env.Clock.Advance(time.Hour + time.Second)
	leaveAlpha(t, env, gid(2))
	env.Clock.Advance(hub.LeftGuildRetention - time.Hour)

	removed, err := removeLeftGuilds(t, env)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Equal(t, []uint64{gid(1)}, owner.DeletedGuilds)
	require.Equal(t, []int64{int64(gid(2)), int64(gid(3))}, alphaGuildIDs(t, env))
}

func TestRunKeepsGuildGoneForExactlyThirtyDays(t *testing.T) {
	env, owner := retentionEnv(t)
	joinAlpha(t, env, gid(1))
	leaveAlpha(t, env, gid(1))
	env.Clock.Advance(hub.LeftGuildRetention)

	removed, err := removeLeftGuilds(t, env)
	require.NoError(t, err)
	require.Zero(t, removed)
	require.Empty(t, owner.DeletedGuilds)
	require.Equal(t, []int64{int64(gid(1))}, alphaGuildIDs(t, env))
}

func TestRunContinuesAfterOwnerError(t *testing.T) {
	env, owner := retentionEnv(t)
	joinAlpha(t, env, gid(1))
	joinAlpha(t, env, gid(2))
	leaveAlpha(t, env, gid(1))
	leaveAlpha(t, env, gid(2))
	env.Clock.Advance(hub.LeftGuildRetention + time.Second)
	boom := errors.New("boom")
	owner.FailGuild[gid(1)] = boom

	removed, err := removeLeftGuilds(t, env)
	require.Equal(t, 1, removed)
	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "delete guild 4194304 of alpha")
	require.Equal(t, []uint64{gid(2)}, owner.DeletedGuilds)
	require.Equal(t, []int64{int64(gid(1))}, alphaGuildIDs(t, env))

	delete(owner.FailGuild, gid(1))
	removed, err = removeLeftGuilds(t, env)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Empty(t, alphaGuildIDs(t, env))
}

func TestRejoinedGuildIsKept(t *testing.T) {
	env, owner := retentionEnv(t)
	joinAlpha(t, env, gid(1))
	leaveAlpha(t, env, gid(1))
	env.Clock.Advance(40 * 24 * time.Hour)
	joinAlpha(t, env, gid(1))

	removed, err := removeLeftGuilds(t, env)
	require.NoError(t, err)
	require.Zero(t, removed)
	require.Empty(t, owner.DeletedGuilds)
	require.Equal(t, []int64{int64(gid(1))}, alphaGuildIDs(t, env))
}

func TestGuildRejoinedDuringRunIsKept(t *testing.T) {
	fake := &testkit.FakeOwner{}
	owner := &rejoiningOwner{FakeOwner: fake}
	env := testkit.New(t, testkit.WithBot("alpha", owner, func(grpc.ServiceRegistrar) {}))
	owner.rejoin = func() { joinAlpha(t, env, gid(2)) }
	joinAlpha(t, env, gid(1))
	joinAlpha(t, env, gid(2))
	leaveAlpha(t, env, gid(1))
	leaveAlpha(t, env, gid(2))
	env.Clock.Advance(hub.LeftGuildRetention + time.Second)

	removed, err := removeLeftGuilds(t, env)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Equal(t, []uint64{gid(1)}, fake.DeletedGuilds)
	require.Equal(t, []int64{int64(gid(2))}, alphaGuildIDs(t, env))
}

type rejoiningOwner struct {
	*testkit.FakeOwner
	rejoin func()
}

func (o *rejoiningOwner) DeleteGuild(ctx context.Context, id uint64) ([]server.CategoryCount, error) {
	if id == gid(1) {
		o.rejoin()
	}
	return o.FakeOwner.DeleteGuild(ctx, id)
}

func retentionEnv(t *testing.T) (*testkit.Env, *testkit.FakeOwner) {
	t.Helper()
	owner := &testkit.FakeOwner{FailGuild: map[uint64]error{}}
	env := testkit.New(t, testkit.WithBot("alpha", owner, func(grpc.ServiceRegistrar) {}))
	return env, owner
}

func joinAlpha(t *testing.T, env *testkit.Env, guild uint64) {
	t.Helper()
	_, err := hubv1.NewGuildServiceClient(env.Conn(t, "alpha")).
		GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: guild, MemberCount: 10})
	require.NoError(t, err)
}

func leaveAlpha(t *testing.T, env *testkit.Env, guild uint64) {
	t.Helper()
	_, err := hubv1.NewGuildServiceClient(env.Conn(t, "alpha")).
		GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: guild})
	require.NoError(t, err)
}

func removeLeftGuilds(t *testing.T, env *testkit.Env) (int, error) {
	t.Helper()
	return hub.RemoveLeftGuilds(context.Background(), env.Pool, env.Server.Owners(), env.Clock.Now())
}

func alphaGuildIDs(t *testing.T, env *testkit.Env) []int64 {
	t.Helper()
	r, err := env.Pool.Query(context.Background(), `SELECT guild_id FROM guilds WHERE bot = 'alpha' ORDER BY guild_id`)
	require.NoError(t, err)
	defer r.Close()
	var ids []int64
	for r.Next() {
		var id int64
		require.NoError(t, r.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, r.Err())
	return ids
}
