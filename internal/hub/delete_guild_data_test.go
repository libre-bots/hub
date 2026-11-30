package hub_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestDeleteGuildDataKeepsTheRegistryRow(t *testing.T) {
	owner := &testkit.FakeOwner{GuildCounts: map[uint64][]server.CategoryCount{
		gid(2): {{Category: "starboard.entries", Count: 4}},
	}}
	env := privacyEnv(t, owner)
	ctx := context.Background()
	guilds := hubv1.NewGuildServiceClient(env.Conn(t, "alpha"))

	_, err := guilds.GuildJoined(ctx, &hubv1.GuildJoinedRequest{GuildId: gid(2)})
	require.NoError(t, err)
	resp, err := privacyClient(t, env, "alpha").DeleteGuildData(ctx, &hubv1.DeleteGuildDataRequest{GuildId: gid(2)})
	require.NoError(t, err)

	require.Equal(t, []uint64{gid(2)}, owner.DeletedGuilds)
	require.Len(t, resp.Deleted, 1)
	require.Equal(t, uint64(4), resp.Deleted[0].Count)
	_, err = guilds.GetGuildSettings(ctx, &hubv1.GetGuildSettingsRequest{GuildId: gid(2)})
	require.NoError(t, err)
}

func TestDeleteGuildDataOwnerError(t *testing.T) {
	owner := &testkit.FakeOwner{FailGuild: map[uint64]error{gid(2): errors.New("boom")}}
	env := privacyEnv(t, owner)

	_, err := privacyClient(t, env, "alpha").DeleteGuildData(context.Background(), &hubv1.DeleteGuildDataRequest{GuildId: gid(2)})
	require.Equal(t, codes.Internal, status.Code(err))
}
