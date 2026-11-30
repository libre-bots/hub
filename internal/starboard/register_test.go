package starboard_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestOnlyTheStarboardTokenReachesTheService(t *testing.T) {
	env := testkit.New(t, testkit.WithServerSetup(starboard.Register))
	req := &starboardv1.GetConfigRequest{GuildId: 1}

	_, err := starboardv1.NewStarboardServiceClient(env.Conn(t, starboard.Bot)).GetConfig(context.Background(), req)
	require.NoError(t, err)

	_, err = starboardv1.NewStarboardServiceClient(env.Conn(t, "alpha")).GetConfig(context.Background(), req)
	require.Equal(t, codes.PermissionDenied, status.Code(err))
}
