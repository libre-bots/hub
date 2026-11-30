package privacy_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestListPendingIsPerBotAndOldestFirst(t *testing.T) {
	env := setup(t, &testkit.FakeOwner{})
	ctx := context.Background()
	alpha, beta := client(t, env, "alpha"), client(t, env, "beta")

	request := func(c hubv1.PrivacyServiceClient, id uint64) {
		_, err := c.RequestUserDeletion(ctx, &hubv1.RequestUserDeletionRequest{UserId: id})
		require.NoError(t, err)
	}
	request(alpha, 9)
	request(alpha, 5)
	env.Clock.Advance(time.Minute)
	request(alpha, 1)
	request(beta, 2)

	got := pending(t, alpha)
	require.Len(t, got, 3)
	require.Equal(t, []uint64{5, 9, 1}, []uint64{got[0].UserId, got[1].UserId, got[2].UserId})

	got = pending(t, beta)
	require.Len(t, got, 1)
	require.Equal(t, uint64(2), got[0].UserId)
}
