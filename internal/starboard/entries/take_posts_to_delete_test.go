package entries_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
)

func TestTakePostsToDeleteHandsOutDueRowsOnce(t *testing.T) {
	c, env := setup(t)
	for _, message := range []uint64{3, 2, 1} {
		queue(t, env, testGuild, testChannel+message, message, nil)
		env.Clock.Advance(time.Second)
	}

	requireMessages := func(posts []*starboardv1.PostToDelete) {
		require.Len(t, posts, 3)
		for i, p := range posts {
			message := uint64(3 - i)
			require.Equal(t, uint64(testGuild), p.GuildId)
			require.Equal(t, testChannel+message, p.ChannelId)
			require.Equal(t, message, p.MessageId)
		}
	}
	requireMessages(take(t, c, allShards))
	require.Empty(t, take(t, c, allShards))
	env.Clock.Advance(59*time.Minute + 59*time.Second)
	require.Empty(t, take(t, c, allShards))
	env.Clock.Advance(time.Second)
	requireMessages(take(t, c, allShards))
}

func TestTakePostsToDeleteWaitsAnHourForRowsHandedOutInAnAnswer(t *testing.T) {
	c, env := setup(t)
	now := env.Clock.Now()
	queue(t, env, testGuild, testChannel, 1, &now)

	require.Empty(t, take(t, c, allShards))
	env.Clock.Advance(time.Hour)
	require.Len(t, take(t, c, allShards), 1)
}

func TestTakePostsToDeleteReturnsOnlyItsShards(t *testing.T) {
	c, env := setup(t)
	join(t, env, 2<<22)
	queue(t, env, testGuild, testChannel, 1, nil)
	queue(t, env, 2<<22, testChannel, 2, nil)

	posts := take(t, c, &hubv1.ShardSet{ShardIds: []uint32{1}, ShardCount: 4})
	require.Len(t, posts, 1)
	require.Equal(t, uint64(testGuild), posts[0].GuildId)
}

func TestTakePostsToDeleteLeavesOutGuildsTheBotIsNotIn(t *testing.T) {
	c, env := setup(t)
	const (
		nobody = 3 << 22
		other  = 4 << 22
		left   = 5 << 22
	)
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO guilds (bot, guild_id, locale, member_count, counted_at, joined_at)
		VALUES ('alpha', $1, 'en', 0, $2, $2)`, int64(other), env.Clock.Now())
	require.NoError(t, err)
	join(t, env, left)
	_, err = env.Pool.Exec(context.Background(), `UPDATE guilds SET left_at = $1 WHERE guild_id = $2`, env.Clock.Now(), int64(left))
	require.NoError(t, err)
	for i, guild := range []uint64{nobody, other, left} {
		queue(t, env, guild, testChannel, uint64(i+1), nil)
	}

	require.Empty(t, take(t, c, allShards))
	join(t, env, left)
	posts := take(t, c, allShards)
	require.Len(t, posts, 1)
	require.Equal(t, uint64(left), posts[0].GuildId)
}

func TestTakePostsToDeleteReturnsAPageAtATime(t *testing.T) {
	c, env := setup(t)
	for i := uint64(1); i <= 250; i++ {
		queue(t, env, testGuild, testChannel, i, nil)
	}

	seen := map[uint64]bool{}
	var sizes []int
	for range 4 {
		posts := take(t, c, allShards)
		sizes = append(sizes, len(posts))
		for _, p := range posts {
			seen[p.MessageId] = true
		}
	}
	require.Equal(t, []int{100, 100, 50, 0}, sizes)
	require.Len(t, seen, 250)
}

func TestTakePostsToDeleteKeepsToAPageWhenTheTableOutgrewItsStatistics(t *testing.T) {
	c, env := setup(t)
	queue(t, env, testGuild, testChannel, 1, nil)
	_, err := env.Pool.Exec(context.Background(), `ANALYZE starboard_post_deletions`)
	require.NoError(t, err)
	for i := uint64(2); i <= 110; i++ {
		queue(t, env, testGuild, testChannel, i, nil)
	}

	require.Len(t, take(t, c, allShards), 100)
}

func TestTwoTakesAtOnceNeverShareARow(t *testing.T) {
	c, env := setup(t)
	for i := uint64(1); i <= 150; i++ {
		queue(t, env, testGuild, testChannel, i, nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	answers := make([]*starboardv1.TakePostsToDeleteResponse, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range answers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			answers[i], errs[i] = c.TakePostsToDelete(ctx, &starboardv1.TakePostsToDeleteRequest{Shards: allShards})
		}()
	}
	wg.Wait()

	seen := map[uint64]bool{}
	for i, answer := range answers {
		require.NoError(t, errs[i])
		for _, p := range answer.Posts {
			require.False(t, seen[p.MessageId], p.MessageId)
			seen[p.MessageId] = true
		}
	}
	require.Len(t, seen, 150)
}

func TestTakePostsToDeleteSkipsRowsAnotherTransactionHolds(t *testing.T) {
	c, env := setup(t)
	for i := uint64(1); i <= 4; i++ {
		queue(t, env, testGuild, testChannel, i, nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	messagesOf := func(posts []*starboardv1.PostToDelete) []uint64 {
		ids := make([]uint64, len(posts))
		for i, p := range posts {
			ids[i] = p.MessageId
		}
		return ids
	}

	held, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer held.Rollback(ctx) //nolint:errcheck
	_, err = held.Exec(ctx, `
		SELECT 1 FROM starboard_post_deletions WHERE guild_id = $1 AND message_id IN (1, 3) FOR UPDATE`, int64(testGuild))
	require.NoError(t, err)

	resp, err := c.TakePostsToDelete(ctx, &starboardv1.TakePostsToDeleteRequest{Shards: allShards})
	require.NoError(t, err)
	require.Equal(t, []uint64{2, 4}, messagesOf(resp.Posts))
	require.NoError(t, held.Commit(ctx))
	require.Equal(t, []uint64{1, 3}, messagesOf(take(t, c, allShards)))
}

func TestTakePostsToDeleteNeverHandsOutAPostAnEntryRecords(t *testing.T) {
	c, env := setup(t)
	postForward(t, c, 1)
	queue(t, env, testGuild, testBoard, postOf(1).MessageId, nil)
	queue(t, env, testGuild, testBoard, 1+9000, nil)

	require.Empty(t, take(t, c, allShards))

	require.Equal(t, starboardv1.Action_ACTION_DELETE, report(t, c, stars(1, 2, 0)).Action)
	posts := take(t, c, allShards)
	require.Len(t, posts, 2)
	require.EqualValues(t, postOf(1).MessageId, posts[0].MessageId)
	require.EqualValues(t, 1+9000, posts[1].MessageId)
}

func TestTakePostsToDeleteRejectsBadShards(t *testing.T) {
	c, _ := setup(t)
	for _, set := range []*hubv1.ShardSet{{ShardIds: []uint32{4}, ShardCount: 4}, nil} {
		_, err := c.TakePostsToDelete(context.Background(), &starboardv1.TakePostsToDeleteRequest{Shards: set})
		requireReason(t, err, hubv1.Reason_REASON_INVALID_SHARDS)
	}
}
