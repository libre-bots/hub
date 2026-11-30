package entries_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestMarkPostRemovedValidatesItsInput(t *testing.T) {
	c, _ := setup(t)
	for _, req := range []*starboardv1.MarkPostRemovedRequest{
		{MessageId: 1, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING},
		{GuildId: testGuild, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING},
	} {
		_, err := c.MarkPostRemoved(context.Background(), req)
		requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	}
	_, err := c.RemoveEntry(context.Background(), &starboardv1.RemoveEntryRequest{MessageId: 1})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	_, err = c.RemoveEntry(context.Background(), &starboardv1.RemoveEntryRequest{GuildId: testGuild})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
}

func TestALostDeleteAnswerComesBackThroughTheQueue(t *testing.T) {
	c, env := setup(t)
	post(t, c, 1)
	report(t, c, stars(1, 2, 0))
	require.Empty(t, take(t, c, allShards))

	env.Clock.Advance(time.Hour)
	posts := take(t, c, allShards)
	require.Len(t, posts, 1)
	require.Equal(t, &starboardv1.PostToDelete{GuildId: testGuild, ChannelId: testBoard, MessageId: postOf(1).MessageId}, posts[0])

	_, err := c.ConfirmPostDeleted(context.Background(), &starboardv1.ConfirmPostDeletedRequest{GuildId: testGuild, MessageId: postOf(1).MessageId})
	require.NoError(t, err)
	env.Clock.Advance(time.Hour)
	require.Empty(t, take(t, c, allShards))
}
