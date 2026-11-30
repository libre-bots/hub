package privacy_test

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

func TestDeleteUserDataClearsTheRequest(t *testing.T) {
	owner := &testkit.FakeOwner{UserCounts: map[uint64][]server.CategoryCount{
		7: {{Category: "starboard.entries", Count: 3}},
	}}
	env := setup(t, owner)
	c := client(t, env, "alpha")
	ctx := context.Background()

	_, err := c.RequestUserDeletion(ctx, &hubv1.RequestUserDeletionRequest{UserId: 7})
	require.NoError(t, err)
	resp, err := c.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: 7})
	require.NoError(t, err)

	require.Equal(t, []uint64{7}, owner.DeletedUsers)
	require.Len(t, resp.Deleted, 1)
	require.Equal(t, uint64(3), resp.Deleted[0].Count)
	require.Empty(t, pending(t, c))
}

func TestDeleteUserDataWithoutRequest(t *testing.T) {
	owner := &testkit.FakeOwner{}
	env := setup(t, owner)

	_, err := client(t, env, "alpha").DeleteUserData(context.Background(), &hubv1.DeleteUserDataRequest{UserId: 7})
	require.NoError(t, err)
	require.Equal(t, []uint64{7}, owner.DeletedUsers)
}

func TestDeleteUserDataKeepsRequestOnOwnerError(t *testing.T) {
	owner := &testkit.FakeOwner{FailUser: map[uint64]error{7: errors.New("disk on fire")}}
	env := setup(t, owner)
	c := client(t, env, "alpha")
	ctx := context.Background()

	_, err := c.RequestUserDeletion(ctx, &hubv1.RequestUserDeletionRequest{UserId: 7})
	require.NoError(t, err)
	_, err = c.DeleteUserData(ctx, &hubv1.DeleteUserDataRequest{UserId: 7})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Equal(t, hubv1.Reason_REASON_UNSPECIFIED, server.ReasonOf(err))
	require.Len(t, pending(t, c), 1)
}
