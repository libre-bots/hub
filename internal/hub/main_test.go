package hub_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestMain(m *testing.M) {
	testkit.Main(m)
}

func gid(n uint64) uint64 { return n << 22 }

func client(t *testing.T, env *testkit.Env, bot string) hubv1.GuildServiceClient {
	t.Helper()
	return hubv1.NewGuildServiceClient(env.Conn(t, bot))
}

func shards(count uint32, ids ...uint32) *hubv1.ShardSet {
	return &hubv1.ShardSet{ShardIds: ids, ShardCount: count}
}

func requireReason(t *testing.T, err error, code codes.Code, r hubv1.Reason) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, code, status.Code(err))
	require.Equal(t, r, server.ReasonOf(err))
}

type row struct {
	locale      string
	memberCount int32
	countedAt   time.Time
	joinedAt    time.Time
	leftAt      *time.Time
}

func loadRow(t *testing.T, env *testkit.Env, bot string, guild uint64) row {
	t.Helper()
	var r row
	err := env.Pool.QueryRow(context.Background(),
		`SELECT locale, member_count, counted_at, joined_at, left_at FROM guilds WHERE bot = $1 AND guild_id = $2`,
		bot, int64(guild)).Scan(&r.locale, &r.memberCount, &r.countedAt, &r.joinedAt, &r.leftAt)
	require.NoError(t, err)
	r.countedAt, r.joinedAt = r.countedAt.UTC(), r.joinedAt.UTC()
	if r.leftAt != nil {
		left := r.leftAt.UTC()
		r.leftAt = &left
	}
	return r
}

func countRows(t *testing.T, env *testkit.Env) int {
	t.Helper()
	var n int
	require.NoError(t, env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM guilds`).Scan(&n))
	return n
}

func join(t *testing.T, c hubv1.GuildServiceClient, guild uint64, locale string, members uint32) {
	t.Helper()
	_, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{
		GuildId: guild, PreferredLocale: locale, MemberCount: members,
	})
	require.NoError(t, err)
}

func locale(t *testing.T, c hubv1.GuildServiceClient, guild uint64) string {
	t.Helper()
	resp, err := c.GetGuildSettings(context.Background(), &hubv1.GetGuildSettingsRequest{GuildId: guild})
	require.NoError(t, err)
	require.Equal(t, guild, resp.Settings.GuildId)
	return resp.Settings.Locale
}

func privacyEnv(t *testing.T, owner *testkit.FakeOwner) *testkit.Env {
	t.Helper()
	return testkit.New(t, testkit.WithBot("alpha", owner, func(grpc.ServiceRegistrar) {}))
}

func privacyClient(t *testing.T, env *testkit.Env, bot string) hubv1.PrivacyServiceClient {
	t.Helper()
	return hubv1.NewPrivacyServiceClient(env.Conn(t, bot))
}

func pendingDeletions(t *testing.T, c hubv1.PrivacyServiceClient) []*hubv1.PendingUserDeletion {
	t.Helper()
	resp, err := c.ListPendingUserDeletions(context.Background(), &hubv1.ListPendingUserDeletionsRequest{})
	require.NoError(t, err)
	return resp.Deletions
}

var bots = []string{"alpha", "beta"}

func joinWithMembers(t *testing.T, env *testkit.Env, bot string, guild uint64, members uint32) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, bot))
	_, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: guild, MemberCount: members})
	require.NoError(t, err)
}

func leaveAs(t *testing.T, env *testkit.Env, bot string, guild uint64) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, bot))
	_, err := c.GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: guild})
	require.NoError(t, err)
}
