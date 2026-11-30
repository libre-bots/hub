package entries_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestConfirmPostDeletedRemovesTheRow(t *testing.T) {
	c, env := setup(t)
	const second = 2 << 22
	queue(t, env, testGuild, testChannel, 7, nil)
	queue(t, env, second, testChannel, 7, nil)

	confirmDeleted := func(guild, message uint64) {
		_, err := c.ConfirmPostDeleted(context.Background(), &starboardv1.ConfirmPostDeletedRequest{GuildId: guild, MessageId: message})
		require.NoError(t, err)
	}
	confirmDeleted(testGuild, 7)
	require.Empty(t, queued(t, env, testGuild))
	require.Len(t, queued(t, env, second), 1)

	confirmDeleted(testGuild, 7)
	confirmDeleted(testGuild, 8)
	require.Len(t, queued(t, env, second), 1)
}

func TestConfirmPostDeletedValidatesItsIds(t *testing.T) {
	c, _ := setup(t)
	for _, req := range []*starboardv1.ConfirmPostDeletedRequest{
		{GuildId: 0, MessageId: 7},
		{GuildId: testGuild, MessageId: 0},
	} {
		_, err := c.ConfirmPostDeleted(context.Background(), req)
		requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	}
}
