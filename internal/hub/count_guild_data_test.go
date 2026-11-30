package hub_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestCountGuildDataKeepsOrder(t *testing.T) {
	owner := &testkit.FakeOwner{GuildCounts: map[uint64][]server.CategoryCount{
		gid(2): {{Category: "b", Count: 1}, {Category: "a", Count: 2}},
	}}
	env := privacyEnv(t, owner)

	resp, err := privacyClient(t, env, "alpha").CountGuildData(context.Background(), &hubv1.CountGuildDataRequest{GuildId: gid(2)})
	require.NoError(t, err)
	require.Len(t, resp.Categories, 2)
	require.Equal(t, "b", resp.Categories[0].Category)
	require.Equal(t, "a", resp.Categories[1].Category)
	require.Equal(t, uint64(2), resp.Categories[1].Count)
}
