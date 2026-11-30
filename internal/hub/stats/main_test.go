package stats_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestMain(m *testing.M) {
	testkit.Main(m)
}

func gid(n uint64) uint64 { return n << 22 }

var bots = []string{"alpha", "beta"}

func join(t *testing.T, env *testkit.Env, bot string, guild uint64, members uint32) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, bot))
	_, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: guild, MemberCount: members})
	require.NoError(t, err)
}

func leave(t *testing.T, env *testkit.Env, bot string, guild uint64) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, bot))
	_, err := c.GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: guild})
	require.NoError(t, err)
}
