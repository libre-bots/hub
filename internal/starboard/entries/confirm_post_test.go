package entries_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/starboard"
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
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 2)
	require.EqualValues(t, postOf(1).MessageId, rows[0].Message)
	require.EqualValues(t, postOf(2).MessageId, rows[1].Message)
	require.False(t, confirm(t, c, 2, token+1, postOf(2)).Kept)
	require.Equal(t, "claimed", stored(t, env, 2).State)
	require.Len(t, queued(t, env, testGuild), 2)

	require.True(t, confirm(t, c, 2, token, postOf(2)).Kept)
	rows = queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.EqualValues(t, postOf(1).MessageId, rows[0].Message)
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
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.EqualValues(t, 602, rows[0].Message)
	require.False(t, confirm(t, c, 1, token, &starboardv1.Post{ChannelId: testBoard, MessageId: 600}).Kept)
	rows = queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.EqualValues(t, 602, rows[0].Message)
	require.EqualValues(t, 600, *stored(t, env, 1).PostMessage)

	queue(t, env, testGuild, testBoard, 600, nil)
	queue(t, env, testGuild, testBoard, 601, nil)
	require.True(t, confirm(t, c, 1, token, forward).Kept)
	rows = queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.EqualValues(t, 602, rows[0].Message)
}

func TestARepeatedConfirmationLeavesAPostTakenMeanwhileQueued(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token := claim(t, c, 1)
	require.True(t, confirm(t, c, 1, token, postOf(1)).Kept)

	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `
		UPDATE starboard_entries SET state = 'off', post_channel_id = NULL, post_message_id = NULL, count_message_id = NULL
		WHERE guild_id = $1 AND message_id = 1`, int64(testGuild))
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `
		INSERT INTO starboard_post_deletions (guild_id, channel_id, message_id, created_at, handed_out_at)
		VALUES ($1, $2, $3, $4, $4)`, int64(testGuild), int64(testBoard), int64(postOf(1).MessageId), env.Clock.Now())
	require.NoError(t, err)

	done := make(chan *starboardv1.ConfirmPostResponse, 1)
	go func() {
		resp, err := c.ConfirmPost(ctx, &starboardv1.ConfirmPostRequest{GuildId: testGuild, MessageId: 1, ClaimToken: token, Post: postOf(1)})
		if err != nil {
			resp = nil
		}
		done <- resp
	}()
	waitForACallBlockedOnALock(t, env)
	require.NoError(t, tx.Commit(ctx))

	resp := <-done
	require.NotNil(t, resp)
	require.False(t, resp.Kept)
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.EqualValues(t, postOf(1).MessageId, rows[0].Message)
}

func TestARefusedConfirmationDoesNotQueueAPostRecordedMeanwhile(t *testing.T) {
	c, env := setup(t)
	tests := []struct {
		name       string
		message    uint64
		wrongToken func(valid uint64) uint64
	}{
		{"no token", 1, func(uint64) uint64 { return 0 }},
		{"another token", 2, func(valid uint64) uint64 { return valid + 1 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			token := claim(t, c, tt.message)

			tx, err := env.Pool.Begin(ctx)
			require.NoError(t, err)
			defer tx.Rollback(ctx) //nolint:errcheck
			_, err = tx.Exec(ctx, `
				UPDATE starboard_entries SET state = 'posted', post_channel_id = $3, post_message_id = $4,
					claim_token = NULL, claimed_at = NULL, first_posted_at = $5
				WHERE guild_id = $1 AND message_id = $2`,
				int64(testGuild), int64(tt.message), int64(testBoard), int64(postOf(tt.message).MessageId), env.Clock.Now())
			require.NoError(t, err)

			done := make(chan *starboardv1.ConfirmPostResponse, 1)
			go func() {
				resp, err := c.ConfirmPost(ctx, &starboardv1.ConfirmPostRequest{
					GuildId: testGuild, MessageId: tt.message, ClaimToken: tt.wrongToken(token), Post: postOf(tt.message),
				})
				if err != nil {
					resp = nil
				}
				done <- resp
			}()
			waitForACallBlockedOnALock(t, env)
			require.NoError(t, tx.Commit(ctx))

			require.NotNil(t, <-done)
			require.Empty(t, queued(t, env, testGuild))
		})
	}
}

func TestARefusedForwardConfirmationQueuesBothMessages(t *testing.T) {
	c, env := setup(t)
	token := claim(t, c, 1)
	env.Clock.Advance(time.Second)
	require.False(t, confirm(t, c, 1, token+1, &starboardv1.Post{ChannelId: testBoard, MessageId: 600, CountMessageId: 601}).Kept)
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 2)
	for i, message := range []int64{600, 601} {
		require.Equal(t, int64(testBoard), rows[i].Channel)
		require.Equal(t, message, rows[i].Message)
		require.True(t, env.Clock.Now().Equal(*rows[i].HandedOutAt))
	}
}

func TestARefusedConfirmationQueuesOnlyInAGuildTheBotJoined(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	const (
		nobody = 2 << 22
		left   = 3 << 22
	)
	join(t, env, left)
	_, err := hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot)).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: left})
	require.NoError(t, err)

	for _, guild := range []uint64{nobody, left} {
		for _, refused := range []struct{ message, token uint64 }{{1, 0}, {2, 5}} {
			resp, err := c.ConfirmPost(ctx, &starboardv1.ConfirmPostRequest{
				GuildId: guild, MessageId: refused.message, ClaimToken: refused.token, Post: postOf(refused.message),
			})
			require.NoError(t, err)
			require.False(t, resp.Kept)
		}
	}
	require.Empty(t, queued(t, env, nobody))
	rows := queued(t, env, left)
	require.Len(t, rows, 2)
	require.EqualValues(t, postOf(1).MessageId, rows[0].Message)
	require.EqualValues(t, postOf(2).MessageId, rows[1].Message)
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
