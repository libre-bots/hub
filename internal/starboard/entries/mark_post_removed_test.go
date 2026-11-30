package entries_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestMarkPostRemovedByEitherMessage(t *testing.T) {
	c, env := setup(t)
	postForward(t, c, 1)
	postForward(t, c, 2)

	byPost := markRemoved(t, c, postOf(1).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING)
	require.Equal(t, starboardv1.Action_ACTION_NONE, byPost.Action)
	require.Equal(t, uint64(1), byPost.Entry.MessageId)
	require.Equal(t, &starboardv1.Post{ChannelId: testBoard, MessageId: 1 + 9000}, byPost.Leftover)

	byCount := markRemoved(t, c, 2+9000, starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING)
	require.Equal(t, uint64(2), byCount.Entry.MessageId)
	require.Equal(t, &starboardv1.Post{ChannelId: testBoard, MessageId: postOf(2).MessageId}, byCount.Leftover)

	for _, m := range []uint64{1, 2} {
		row := stored(t, env, m)
		require.Equal(t, "off", row.State)
		require.Nil(t, row.PostMessage)
		require.Nil(t, row.CountMessage)
		require.Nil(t, row.PostChannel)
	}

	post(t, c, 3)
	require.Nil(t, markRemoved(t, c, postOf(3).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING).Leftover)

	none := markRemoved(t, c, 777, starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST)
	require.Equal(t, starboardv1.Action_ACTION_NONE, none.Action)
	require.Nil(t, none.Entry)
}

func TestMarkPostRemovedQueuesTheOtherMessage(t *testing.T) {
	c, env := setup(t)
	postForward(t, c, 1)
	postForward(t, c, 2)
	post(t, c, 3)
	env.Clock.Advance(time.Minute)

	markRemoved(t, c, postOf(3).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING)
	require.Empty(t, queued(t, env, testGuild))

	markRemoved(t, c, postOf(1).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING)
	markRemoved(t, c, 2+9000, starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING)
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 2)
	for i, message := range []uint64{postOf(2).MessageId, 1 + 9000} {
		require.Equal(t, int64(testBoard), rows[i].Channel)
		require.EqualValues(t, message, rows[i].Message)
		require.True(t, env.Clock.Now().Equal(*rows[i].HandedOutAt))
	}
}

func TestMarkPostRemovedActions(t *testing.T) {
	c, env := setup(t)

	t.Run("nothing", func(t *testing.T) {
		post(t, c, 1)
		resp := markRemoved(t, c, postOf(1).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_NOTHING)
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_OFF, resp.Entry.State)
		require.Nil(t, resp.Entry.Post)
		require.Equal(t, "off", stored(t, env, 1).State)
		_, _, exists := storedFlags(t, env, 1)
		require.False(t, exists)
	})

	t.Run("repost", func(t *testing.T) {
		post(t, c, 2)
		resp := markRemoved(t, c, postOf(2).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST)
		require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
		require.NotZero(t, resp.ClaimToken)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_CLAIMED, resp.Entry.State)
		require.Equal(t, uint64(testBoard), resp.Entry.BoardChannelId)
		row := stored(t, env, 2)
		require.Equal(t, "claimed", row.State)
		require.EqualValues(t, resp.ClaimToken, *row.ClaimToken)
		require.True(t, env.Clock.Now().Equal(*row.ClaimedAt))
		require.Nil(t, row.PostMessage)
		require.True(t, confirm(t, c, 2, resp.ClaimToken, &starboardv1.Post{ChannelId: testBoard, MessageId: 99}).Kept)
	})

	t.Run("repost_of_a_frozen_message_stays_off", func(t *testing.T) {
		post(t, c, 3)
		setFlags(t, env, 3, false, true, false)
		resp := markRemoved(t, c, postOf(3).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST)
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Zero(t, resp.ClaimToken)
		require.Equal(t, "off", stored(t, env, 3).State)
	})

	t.Run("repost_of_a_trashed_message_stays_off", func(t *testing.T) {
		post(t, c, 4)
		setFlags(t, env, 4, false, false, true)
		resp := markRemoved(t, c, postOf(4).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST)
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Equal(t, "off", stored(t, env, 4).State)
	})

	t.Run("repost_of_a_deleted_original_stays_off", func(t *testing.T) {
		post(t, c, 5)
		removeEntry(t, c, 5, false)
		resp := markRemoved(t, c, postOf(5).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST)
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Equal(t, "off", stored(t, env, 5).State)
	})

	t.Run("freeze", func(t *testing.T) {
		post(t, c, 6)
		resp := markRemoved(t, c, postOf(6).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE)
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.True(t, resp.Entry.Flags.Frozen)
		require.False(t, resp.Entry.Flags.Trashed)
		require.Equal(t, "off", stored(t, env, 6).State)
		frozen, trashed, _ := storedFlags(t, env, 6)
		require.True(t, frozen)
		require.False(t, trashed)
	})

	t.Run("trash", func(t *testing.T) {
		post(t, c, 7)
		setFlags(t, env, 7, true, false, false)
		resp := markRemoved(t, c, postOf(7).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_TRASH)
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.True(t, resp.Entry.Flags.Frozen)
		require.True(t, resp.Entry.Flags.Trashed)
		require.True(t, resp.Entry.Flags.Locked)
		frozen, trashed, _ := storedFlags(t, env, 7)
		require.True(t, frozen)
		require.True(t, trashed)
	})

	t.Run("unspecified", func(t *testing.T) {
		post(t, c, 8)
		_, err := c.MarkPostRemoved(context.Background(), &starboardv1.MarkPostRemovedRequest{GuildId: testGuild, MessageId: postOf(8).MessageId})
		requireReason(t, err, hubv1.Reason_REASON_INVALID_SETTING)
		require.Equal(t, "posted", stored(t, env, 8).State)
	})
}

func TestARepostClaimGivenAfterWaitingOnTheEntryStartsAfterTheWait(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	post(t, c, 1)

	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SELECT 1 FROM starboard_entries WHERE guild_id = $1 AND message_id = 1 FOR UPDATE`, int64(testGuild))
	require.NoError(t, err)

	done := make(chan *starboardv1.MarkPostRemovedResponse, 1)
	go func() {
		resp, err := c.MarkPostRemoved(ctx, &starboardv1.MarkPostRemovedRequest{
			GuildId: testGuild, MessageId: postOf(1).MessageId, OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_REPOST,
		})
		if err != nil {
			resp = nil
		}
		done <- resp
	}()
	waitForACallBlockedOnALock(t, env)
	env.Clock.Advance(2 * time.Minute)
	require.NoError(t, tx.Commit(ctx))

	resp := <-done
	require.NotNil(t, resp)
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	require.True(t, env.Clock.Now().Equal(*stored(t, env, 1).ClaimedAt))
}
