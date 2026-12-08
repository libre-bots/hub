package github_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
)

func TestOnlyTheToolsTokenReachesTheService(t *testing.T) {
	f := setup(t)
	req := &toolsv1.ListConnectionsRequest{GuildId: gid(1)}

	_, err := f.c.ListConnections(context.Background(), req)
	require.NoError(t, err)

	for _, bot := range []string{"alpha", "starboard"} {
		_, err = toolsv1.NewGitHubServiceClient(f.env.Conn(t, bot)).ListConnections(context.Background(), req)
		require.Equal(t, codes.PermissionDenied, status.Code(err), bot)
	}
}
