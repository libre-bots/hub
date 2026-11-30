package entries_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestRemoveEntryWithTheOriginalDeletesThePost(t *testing.T) {
	c, env := setup(t)
	post(t, c, 1)
	setFlags(t, env, 1, true, true, false)

	resp := removeEntry(t, c, 1, true)
	require.Equal(t, postOf(1).MessageId, resp.Post.MessageId)
	require.Equal(t, uint64(testBoard), resp.Post.ChannelId)
	require.Nil(t, stored(t, env, 1))
	_, _, exists := storedFlags(t, env, 1)
	require.False(t, exists)

	require.Nil(t, removeEntry(t, c, 2, true).Post)

	setFlags(t, env, 3, false, true, false)
	require.Nil(t, removeEntry(t, c, 3, true).Post)
	_, _, exists = storedFlags(t, env, 3)
	require.False(t, exists)

	claim(t, c, 4)
	require.Nil(t, removeEntry(t, c, 4, true).Post)
	require.Nil(t, stored(t, env, 4))
}

func TestRemoveEntryWithoutDeletingKeepsThePostAndFreezesCounts(t *testing.T) {
	c, env := setup(t)
	post(t, c, 1)
	env.Clock.Advance(time.Minute)

	require.Nil(t, removeEntry(t, c, 1, false).Post)
	row := stored(t, env, 1)
	require.True(t, row.OriginalDelete)
	require.Equal(t, "posted", row.State)
	require.NotNil(t, row.PostMessage)
	require.True(t, env.Clock.Now().Equal(row.UpdatedAt))

	before := stored(t, env, 1)
	resp := report(t, c, stars(1, 0, 9))
	require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
	require.True(t, resp.Entry.OriginalDeleted)
	require.Equal(t, before, stored(t, env, 1))

	require.Nil(t, removeEntry(t, c, 2, false).Post)
	require.Nil(t, stored(t, env, 2))
}

func TestRemoveEntryQueuesThePost(t *testing.T) {
	c, env := setup(t)
	post(t, c, 1)
	env.Clock.Advance(time.Minute)
	removeEntry(t, c, 1, true)
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.Equal(t, int64(testBoard), rows[0].Channel)
	require.EqualValues(t, postOf(1).MessageId, rows[0].Message)
	require.True(t, env.Clock.Now().Equal(*rows[0].HandedOutAt))

	post(t, c, 2)
	removeEntry(t, c, 2, false)
	claim(t, c, 3)
	removeEntry(t, c, 3, true)
	require.Len(t, queued(t, env, testGuild), 1)
}
