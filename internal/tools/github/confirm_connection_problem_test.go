package github_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	toolsv1 "github.com/libre-bots/hub/gen/librebots/tools/v1"
)

func TestConfirmConnectionProblemRemovesOnlyTheGuildsProblem(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	conn := f.create(t, gid(1)).Connection
	f.pause(t, conn)
	var id uint64
	require.NoError(t, f.env.Pool.QueryRow(ctx, "SELECT id FROM tools_github_problems WHERE connection_id = $1", conn.Id).Scan(&id))

	_, err := f.c.ConfirmConnectionProblem(ctx, &toolsv1.ConfirmConnectionProblemRequest{GuildId: gid(2), ProblemId: id})
	require.NoError(t, err)
	require.Equal(t, 1, f.count(t, "tools_github_problems", conn.Id))

	for range 2 {
		_, err = f.c.ConfirmConnectionProblem(ctx, &toolsv1.ConfirmConnectionProblemRequest{GuildId: gid(1), ProblemId: id})
		require.NoError(t, err)
		require.Zero(t, f.count(t, "tools_github_problems", conn.Id))
	}

	_, err = f.c.ConfirmConnectionProblem(ctx, &toolsv1.ConfirmConnectionProblemRequest{GuildId: gid(1)})
	requireReason(t, err, codes.InvalidArgument, hubv1.Reason_REASON_INVALID_ID)
}
