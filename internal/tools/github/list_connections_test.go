package github_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
)

func TestListConnectionsReturnsTheGuildsOldestFirst(t *testing.T) {
	f := setup(t)
	first := f.create(t, gid(1)).Connection
	f.env.Clock.Advance(time.Minute)
	f.create(t, gid(2))
	f.env.Clock.Advance(time.Minute)
	second := f.create(t, gid(1)).Connection

	resp, err := f.c.ListConnections(context.Background(), &toolsv1.ListConnectionsRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Len(t, resp.Connections, 2)
	require.True(t, proto.Equal(first, resp.Connections[0]), resp.Connections[0])
	require.True(t, proto.Equal(second, resp.Connections[1]), resp.Connections[1])

	resp, err = f.c.ListConnections(context.Background(), &toolsv1.ListConnectionsRequest{GuildId: gid(3)})
	require.NoError(t, err)
	require.Empty(t, resp.Connections)
}
