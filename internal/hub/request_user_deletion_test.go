package hub_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestRequestUserDeletionIsIdempotent(t *testing.T) {
	env := privacyEnv(t, &testkit.FakeOwner{})
	c := privacyClient(t, env, "alpha")
	first := env.Clock.Now()

	_, err := c.RequestUserDeletion(context.Background(), &hubv1.RequestUserDeletionRequest{UserId: 7})
	require.NoError(t, err)
	env.Clock.Advance(time.Hour)
	_, err = c.RequestUserDeletion(context.Background(), &hubv1.RequestUserDeletionRequest{UserId: 7})
	require.NoError(t, err)

	got := pendingDeletions(t, c)
	require.Len(t, got, 1)
	require.Equal(t, uint64(7), got[0].UserId)
	require.True(t, first.Equal(got[0].RequestedAt.AsTime()))
}
