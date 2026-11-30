package entries_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestALateConfirmationAfterATakeOverIsNotKept(t *testing.T) {
	c, env := setup(t)
	first := claim(t, c, 1)
	env.Clock.Advance(61 * time.Second)
	second := report(t, c, stars(1, 3, 0))
	require.Equal(t, starboardv1.Action_ACTION_CREATE, second.Action)

	late := confirm(t, c, 1, first, postOf(1))
	require.False(t, late.Kept)
	require.Zero(t, late.Upvotes)
	require.Equal(t, "claimed", stored(t, env, 1).State)

	report(t, c, stars(1, 6, 1))
	kept := confirm(t, c, 1, second.ClaimToken, postOf(1))
	require.True(t, kept.Kept)
	require.EqualValues(t, 6, kept.Upvotes)
	require.EqualValues(t, 1, kept.Downvotes)
	row := stored(t, env, 1)
	require.Equal(t, "posted", row.State)
	require.Nil(t, row.ClaimToken)
	require.Nil(t, row.ClaimedAt)
}

func TestConfirmPostKeepsAnExpiredClaimNobodyTookOver(t *testing.T) {
	c, env := setup(t)
	token := claim(t, c, 1)
	env.Clock.Advance(10 * time.Minute)
	require.True(t, confirm(t, c, 1, token, postOf(1)).Kept)
	require.Equal(t, "posted", stored(t, env, 1).State)
}

func TestConfirmPostRecordsOnlyTheFirstPost(t *testing.T) {
	c, env := setup(t)
	token := claim(t, c, 1)
	require.Nil(t, stored(t, env, 1).FirstPostedAt)
	env.Clock.Advance(time.Second)
	require.True(t, confirm(t, c, 1, token, postOf(1)).Kept)
	postedAt := env.Clock.Now()
	require.NotNil(t, stored(t, env, 1).FirstPostedAt)
	require.True(t, postedAt.Equal(*stored(t, env, 1).FirstPostedAt))

	env.Clock.Advance(time.Minute)
	moved := stars(1, 5, 0)
	moved.BoardChannelId = otherBoard
	resp := report(t, c, moved)
	require.Equal(t, starboardv1.Action_ACTION_MOVE, resp.Action)
	require.True(t, confirm(t, c, 1, resp.ClaimToken, &starboardv1.Post{ChannelId: otherBoard, MessageId: 7001}).Kept)
	require.True(t, postedAt.Equal(*stored(t, env, 1).FirstPostedAt))
}

func TestConfirmPostChangesNothingWithoutAMatchingClaim(t *testing.T) {
	c, env := setup(t)
	require.False(t, confirm(t, c, 1, 5, postOf(1)).Kept)
	require.Nil(t, stored(t, env, 1))

	token := claim(t, c, 2)
	require.False(t, confirm(t, c, 2, 0, postOf(2)).Kept)
	require.False(t, confirm(t, c, 2, token+1, postOf(2)).Kept)
	require.Equal(t, "claimed", stored(t, env, 2).State)

	require.True(t, confirm(t, c, 2, token, postOf(2)).Kept)
}

func TestARepeatedConfirmationKeepsTheRecordedPost(t *testing.T) {
	c, env := setup(t)
	token := claim(t, c, 1)
	forward := &starboardv1.Post{ChannelId: testBoard, MessageId: 600, CountMessageId: 601}
	require.True(t, confirm(t, c, 1, token, forward).Kept)
	report(t, c, stars(1, 4, 0))

	again := confirm(t, c, 1, token, forward)
	require.True(t, again.Kept)
	require.EqualValues(t, 4, again.Upvotes)
	require.False(t, confirm(t, c, 1, token, &starboardv1.Post{ChannelId: testBoard, MessageId: 602, CountMessageId: 601}).Kept)
	require.False(t, confirm(t, c, 1, token, &starboardv1.Post{ChannelId: testBoard, MessageId: 600}).Kept)
	require.EqualValues(t, 600, *stored(t, env, 1).PostMessage)
}

func TestConfirmPostStoresTheCountMessage(t *testing.T) {
	c, env := setup(t)
	token := claim(t, c, 1)
	forward := &starboardv1.Post{ChannelId: testBoard, MessageId: 600, CountMessageId: 601}
	require.True(t, confirm(t, c, 1, token, forward).Kept)
	row := stored(t, env, 1)
	require.EqualValues(t, 600, *row.PostMessage)
	require.EqualValues(t, 601, *row.CountMessage)

	token = claim(t, c, 2)
	require.True(t, confirm(t, c, 2, token, postOf(2)).Kept)
	require.Nil(t, stored(t, env, 2).CountMessage)
}

func TestConfirmPostValidatesItsInput(t *testing.T) {
	c, _ := setup(t)
	tests := []struct {
		name string
		req  *starboardv1.ConfirmPostRequest
	}{
		{"guild zero", &starboardv1.ConfirmPostRequest{MessageId: 1, ClaimToken: 1, Post: postOf(1)}},
		{"message zero", &starboardv1.ConfirmPostRequest{GuildId: testGuild, ClaimToken: 1, Post: postOf(1)}},
		{"missing post", &starboardv1.ConfirmPostRequest{GuildId: testGuild, MessageId: 1, ClaimToken: 1}},
		{"post channel zero", &starboardv1.ConfirmPostRequest{GuildId: testGuild, MessageId: 1, ClaimToken: 1, Post: &starboardv1.Post{MessageId: 2}}},
		{"post message zero", &starboardv1.ConfirmPostRequest{GuildId: testGuild, MessageId: 1, ClaimToken: 1, Post: &starboardv1.Post{ChannelId: 2}}},
		{"count message 2^63", &starboardv1.ConfirmPostRequest{GuildId: testGuild, MessageId: 1, ClaimToken: 1, Post: &starboardv1.Post{ChannelId: 2, MessageId: 3, CountMessageId: 1 << 63}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.ConfirmPost(context.Background(), tt.req)
			requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
		})
	}
}
