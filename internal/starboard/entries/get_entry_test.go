package entries_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestGetEntryByTheOriginalItsPostOrItsCountMessage(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	postForward(t, c, 1)
	setFlags(t, env, 1, true, false, false)
	want := &starboardv1.Post{ChannelId: testBoard, MessageId: postOf(1).MessageId, CountMessageId: 1 + 9000}

	for _, id := range []uint64{1, want.MessageId, want.CountMessageId} {
		resp, err := c.GetEntry(ctx, &starboardv1.GetEntryRequest{GuildId: testGuild, MessageId: id})
		require.NoError(t, err, id)
		require.Equal(t, uint64(1), resp.Entry.MessageId, id)
		require.Equal(t, uint64(testAuthor), resp.Entry.AuthorId, id)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_POSTED, resp.Entry.State, id)
		require.EqualValues(t, 3, resp.Entry.Upvotes, id)
		require.True(t, proto.Equal(want, resp.Entry.Post), id)
		require.True(t, resp.Entry.Flags.Locked, id)
		require.False(t, resp.Entry.Flags.Frozen, id)
	}

	for _, req := range []*starboardv1.GetEntryRequest{
		{GuildId: testGuild, MessageId: 777},
		{GuildId: 2 << 22, MessageId: 1},
	} {
		resp, err := c.GetEntry(ctx, req)
		require.NoError(t, err)
		require.Nil(t, resp.Entry)
	}

	for _, req := range []*starboardv1.GetEntryRequest{
		{GuildId: 0, MessageId: 1},
		{GuildId: 1 << 63, MessageId: 1},
		{GuildId: testGuild, MessageId: 0},
		{GuildId: testGuild, MessageId: 1 << 63},
	} {
		_, err := c.GetEntry(ctx, req)
		requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
	}
}
