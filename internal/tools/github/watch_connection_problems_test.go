package github_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
)

func (f fixture) watch(t *testing.T, shards ...uint32) (toolsv1.GitHubService_WatchConnectionProblemsClient, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	stream, err := f.c.WatchConnectionProblems(ctx, &toolsv1.WatchConnectionProblemsRequest{
		Shards: &hubv1.ShardSet{ShardIds: shards, ShardCount: 2},
	})
	require.NoError(t, err)
	_, err = stream.Header()
	require.NoError(t, err)
	return stream, cancel
}

func receiveProblem(t *testing.T, stream toolsv1.GitHubService_WatchConnectionProblemsClient) *toolsv1.WatchConnectionProblemsResponse {
	t.Helper()
	resp, err := stream.Recv()
	require.NoError(t, err)
	return resp
}

func TestWatchSendsTheUnconfirmedProblemsOfItsShards(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	odd := f.create(t, gid(1)).Connection
	even := f.create(t, gid(2)).Connection
	f.pause(t, odd)
	f.pause(t, even)

	stream, cancel := f.watch(t, 1)
	resp := receiveProblem(t, stream)
	problem := resp.Problem
	require.NotNil(t, problem)
	require.Equal(t, gid(1), problem.GuildId)
	require.Equal(t, odd.Id, problem.ConnectionId)
	require.Equal(t, odd.ChannelId, problem.ChannelId)
	require.Equal(t, toolsv1.ProblemKind_PROBLEM_KIND_WEBHOOK_GONE, problem.Kind)
	require.Equal(t, f.env.Clock.Now(), problem.CreatedAt.AsTime())
	require.True(t, receiveProblem(t, stream).SnapshotDone)

	third := f.create(t, gid(3)).Connection
	f.create(t, gid(4))
	f.pause(t, third)
	resp = receiveProblem(t, stream)
	require.Equal(t, third.Id, resp.GetProblem().GetConnectionId())
	cancel()

	_, err := f.c.ConfirmConnectionProblem(ctx, &toolsv1.ConfirmConnectionProblemRequest{GuildId: gid(1), ProblemId: problem.ProblemId})
	require.NoError(t, err)
	stream, _ = f.watch(t, 1)
	require.Equal(t, third.Id, receiveProblem(t, stream).GetProblem().GetConnectionId())
	require.True(t, receiveProblem(t, stream).SnapshotDone)

	stream, _ = f.watch(t, 0)
	require.Equal(t, even.Id, receiveProblem(t, stream).GetProblem().GetConnectionId())
	require.True(t, receiveProblem(t, stream).SnapshotDone)
}

func TestWatchLeavesOutGuildsTheBotLeft(t *testing.T) {
	f := setup(t)
	conn := f.create(t, gid(1)).Connection
	f.pause(t, conn)
	_, err := hubv1.NewGuildServiceClient(f.env.Conn(t, "tools")).GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: gid(1)})
	require.NoError(t, err)

	stream, _ := f.watch(t, 0, 1)
	require.True(t, receiveProblem(t, stream).SnapshotDone)
}

func TestWatchRejectsInvalidShards(t *testing.T) {
	f := setup(t)
	stream, err := f.c.WatchConnectionProblems(context.Background(), &toolsv1.WatchConnectionProblemsRequest{
		Shards: &hubv1.ShardSet{ShardIds: []uint32{2}, ShardCount: 2},
	})
	require.NoError(t, err)
	_, err = stream.Recv()
	requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_SHARDS)
}

func TestWatchEndsWhenTheHubShutsDown(t *testing.T) {
	f := setup(t)
	stream, _ := f.watch(t, 0)
	require.True(t, receiveProblem(t, stream).SnapshotDone)

	go f.env.Server.Shutdown(context.Background())
	_, err := stream.Recv()
	require.Equal(t, codes.Unavailable, status.Code(err), err)
}
