package entries_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestListEntriesByAuthor(t *testing.T) {
	c, env := setup(t)
	const otherGuild = 2 << 22
	post(t, c, 2)
	post(t, c, 1)
	setFlags(t, env, 1, false, true, false)
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_entries (guild_id, message_id, channel_id, author_id, state, created_at, updated_at)
		VALUES ($1, 7, 20, $2, 'off', $3, $3), ($1, 8, 20, 31, 'off', $3, $3)`,
		int64(otherGuild), int64(testAuthor), env.Clock.Now())
	require.NoError(t, err)
	_, err = env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_entries (guild_id, message_id, channel_id, author_id, state, created_at, updated_at)
		VALUES ($1, 9, 20, 31, 'off', $2, $2)`, int64(testGuild), env.Clock.Now())
	require.NoError(t, err)

	resp, err := c.ListEntriesByAuthor(context.Background(), &starboardv1.ListEntriesByAuthorRequest{AuthorId: testAuthor})
	require.NoError(t, err)
	require.Len(t, resp.Entries, 3)
	var ids [][2]uint64
	for _, e := range resp.Entries {
		require.Equal(t, uint64(testAuthor), e.AuthorId)
		ids = append(ids, [2]uint64{e.GuildId, e.MessageId})
	}
	require.Equal(t, [][2]uint64{{testGuild, 1}, {testGuild, 2}, {otherGuild, 7}}, ids)
	require.True(t, resp.Entries[0].Flags.Frozen)
	require.False(t, resp.Entries[1].Flags.Frozen)
	require.Equal(t, starboardv1.EntryState_ENTRY_STATE_POSTED, resp.Entries[1].State)
	require.NotNil(t, resp.Entries[1].Post)

	none, err := c.ListEntriesByAuthor(context.Background(), &starboardv1.ListEntriesByAuthorRequest{AuthorId: 999})
	require.NoError(t, err)
	require.Empty(t, none.Entries)
}
