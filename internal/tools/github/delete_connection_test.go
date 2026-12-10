package github_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
	"github.com/libre-bots/hub/internal/store/sqlc"
)

func TestDeleteConnectionTakesItsMessagesAndProblemsAlong(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	conn := f.create(t, gid(1)).Connection
	other := f.create(t, gid(1)).Connection
	q := sqlc.New(f.env.Pool)
	for _, c := range []*toolsv1.Connection{conn, other} {
		require.NoError(t, q.QueueGitHubMessage(ctx, sqlc.QueueGitHubMessageParams{ConnectionID: c.Id, Message: []byte(`{}`), Now: f.env.Clock.Now()}))
		_, err := q.InsertGitHubDelivery(ctx, sqlc.InsertGitHubDeliveryParams{ConnectionID: c.Id, DeliveryID: "d", Now: f.env.Clock.Now()})
		require.NoError(t, err)
	}
	f.pause(t, conn)

	_, err := f.c.DeleteConnection(ctx, &toolsv1.DeleteConnectionRequest{GuildId: gid(2), ConnectionId: conn.Id})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_CONNECTION_NOT_FOUND)

	resp, err := f.c.DeleteConnection(ctx, &toolsv1.DeleteConnectionRequest{GuildId: gid(1), ConnectionId: conn.Id})
	require.NoError(t, err)
	require.Equal(t, conn.Id, resp.Connection.Id)
	require.Equal(t, conn.WebhookId, resp.Connection.WebhookId)
	for _, table := range []string{"tools_github_queue", "tools_github_deliveries", "tools_github_problems"} {
		require.Zero(t, f.count(t, table, conn.Id), table)
	}
	require.Equal(t, 1, f.count(t, "tools_github_queue", other.Id))

	listed, err := f.c.ListConnections(ctx, &toolsv1.ListConnectionsRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Len(t, listed.Connections, 1)
	require.True(t, proto.Equal(other, listed.Connections[0]))

	_, err = f.c.DeleteConnection(ctx, &toolsv1.DeleteConnectionRequest{GuildId: gid(1), ConnectionId: conn.Id})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_CONNECTION_NOT_FOUND)
}

func TestDeleteConnectionChecksTheExpectedChannel(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	conn := f.create(t, gid(1)).Connection
	other := f.create(t, gid(1)).Connection
	require.NoError(t, sqlc.New(f.env.Pool).QueueGitHubMessage(ctx, sqlc.QueueGitHubMessageParams{ConnectionID: conn.Id, Message: []byte(`{}`), Now: f.env.Clock.Now()}))
	before := f.rowJSON(t, conn.Id)

	_, err := f.c.DeleteConnection(ctx, &toolsv1.DeleteConnectionRequest{GuildId: gid(1), ConnectionId: conn.Id, ExpectedChannelId: conn.ChannelId + 1})
	requireReason(t, err, codes.FailedPrecondition, hubv1.Reason_REASON_CONNECTION_CHANGED)
	require.Equal(t, before, f.rowJSON(t, conn.Id))
	require.Equal(t, 1, f.count(t, "tools_github_queue", conn.Id))

	resp, err := f.c.DeleteConnection(ctx, &toolsv1.DeleteConnectionRequest{GuildId: gid(1), ConnectionId: conn.Id, ExpectedChannelId: conn.ChannelId})
	require.NoError(t, err)
	require.Equal(t, conn.Id, resp.Connection.Id)
	require.Zero(t, f.count(t, "tools_github_queue", conn.Id))

	_, err = f.c.DeleteConnection(ctx, &toolsv1.DeleteConnectionRequest{GuildId: gid(1), ConnectionId: conn.Id, ExpectedChannelId: conn.ChannelId})
	requireReason(t, err, codes.NotFound, hubv1.Reason_REASON_CONNECTION_NOT_FOUND)

	_, err = f.c.DeleteConnection(ctx, &toolsv1.DeleteConnectionRequest{GuildId: gid(1), ConnectionId: other.Id})
	require.NoError(t, err)
	listed, err := f.c.ListConnections(ctx, &toolsv1.ListConnectionsRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Empty(t, listed.Connections)
}
