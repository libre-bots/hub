package hub_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestCountUserDataAsksTheCallingBotsOwner(t *testing.T) {
	owner := &testkit.FakeOwner{UserCounts: map[uint64][]server.CategoryCount{
		7: {{Category: "starboard.entries", Count: 3}},
	}}
	env := privacyEnv(t, owner)
	ctx := context.Background()

	resp, err := privacyClient(t, env, "alpha").CountUserData(ctx, &hubv1.CountUserDataRequest{UserId: 7})
	require.NoError(t, err)
	require.Len(t, resp.Categories, 1)
	require.Equal(t, "starboard.entries", resp.Categories[0].Category)
	require.Equal(t, uint64(3), resp.Categories[0].Count)

	resp, err = privacyClient(t, env, "beta").CountUserData(ctx, &hubv1.CountUserDataRequest{UserId: 7})
	require.NoError(t, err)
	require.Empty(t, resp.Categories)
}
