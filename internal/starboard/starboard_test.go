package starboard_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestOnlyTheStarboardTokenReachesTheServices(t *testing.T) {
	env := testkit.New(t, testkit.WithServerSetup(starboard.Register))
	req := &starboardv1.GetConfigRequest{GuildId: 1}

	_, err := starboardv1.NewConfigServiceClient(env.Conn(t, starboard.Bot)).GetConfig(context.Background(), req)
	require.Equal(t, codes.NotFound, status.Code(err), err)
	require.Equal(t, hubv1.Reason_REASON_GUILD_NOT_REGISTERED, server.ReasonOf(err))

	_, err = starboardv1.NewConfigServiceClient(env.Conn(t, "alpha")).GetConfig(context.Background(), req)
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	entry := &starboardv1.GetEntryRequest{GuildId: 1, MessageId: 1}
	_, err = starboardv1.NewEntryServiceClient(env.Conn(t, starboard.Bot)).GetEntry(context.Background(), entry)
	require.NoError(t, err)

	_, err = starboardv1.NewEntryServiceClient(env.Conn(t, "alpha")).GetEntry(context.Background(), entry)
	require.Equal(t, codes.PermissionDenied, status.Code(err))
}
