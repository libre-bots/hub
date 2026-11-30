package entries_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/starboard/entries"
)

func TestStaleClaimsAreCleared(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	neverPosted := claim(t, c, 1)
	post(t, c, 2)
	moved := stars(2, 3, 0)
	moved.BoardChannelId = otherBoard
	require.Equal(t, starboardv1.Action_ACTION_MOVE, report(t, c, moved).Action)
	env.Clock.Advance(23 * time.Hour)
	claim(t, c, 3)
	env.Clock.Advance(2 * time.Hour)

	n, err := entries.ClearStaleClaims(ctx, env.Pool, env.Clock.Now())
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	require.Nil(t, stored(t, env, 1))
	off := stored(t, env, 2)
	require.Equal(t, "off", off.State)
	require.Nil(t, off.ClaimToken)
	require.Nil(t, off.ClaimedAt)
	require.Nil(t, off.PostMessage)
	require.NotNil(t, off.FirstPostedAt)
	require.Equal(t, "claimed", stored(t, env, 3).State)
	require.False(t, confirm(t, c, 1, neverPosted, postOf(1)).Kept)
}

func TestClearingStaleClaimsSkipsEntriesInUse(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	claim(t, c, 1)
	env.Clock.Advance(25 * time.Hour)

	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, "SELECT 1 FROM starboard_entries WHERE guild_id = $1 AND message_id = 1 FOR UPDATE", int64(testGuild))
	require.NoError(t, err)

	n, err := entries.ClearStaleClaims(ctx, env.Pool, env.Clock.Now())
	require.NoError(t, err)
	require.Zero(t, n)
	require.NoError(t, tx.Commit(ctx))

	n, err = entries.ClearStaleClaims(ctx, env.Pool, env.Clock.Now())
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Nil(t, stored(t, env, 1))
}
