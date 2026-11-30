package entries_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestReportStars(t *testing.T) {
	c, env := setup(t)

	t.Run("any_frozen_changes_nothing", func(t *testing.T) {
		post(t, c, 1)
		before := stored(t, env, 1)
		setFlags(t, env, 1, false, true, false)
		resp := report(t, c, stars(1, 0, 5))
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_POSTED, resp.Entry.State)
		require.EqualValues(t, 3, resp.Entry.Upvotes)
		require.True(t, resp.Entry.Flags.Frozen)
		require.Equal(t, before, stored(t, env, 1))
	})

	t.Run("any_trashed_changes_nothing", func(t *testing.T) {
		setFlags(t, env, 2, false, false, true)
		resp := report(t, c, stars(2, 9, 0))
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Nil(t, resp.Entry)
		require.Nil(t, stored(t, env, 2))
	})

	t.Run("none_at_required_creates", func(t *testing.T) {
		resp := report(t, c, stars(3, 4, 1))
		require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
		require.NotZero(t, resp.ClaimToken)
		require.Nil(t, resp.OldPost)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_CLAIMED, resp.Entry.State)
		require.Equal(t, uint64(testBoard), resp.Entry.BoardChannelId)
		require.Equal(t, uint64(testChannel), resp.Entry.ChannelId)
		require.Equal(t, uint64(testAuthor), resp.Entry.AuthorId)
		require.EqualValues(t, 4, resp.Entry.Upvotes)
		require.EqualValues(t, 1, resp.Entry.Downvotes)
		require.Nil(t, resp.Entry.Post)
		row := stored(t, env, 3)
		require.Equal(t, "claimed", row.State)
		require.EqualValues(t, resp.ClaimToken, *row.ClaimToken)
		require.True(t, env.Clock.Now().Equal(*row.ClaimedAt))
	})

	t.Run("none_below_required_stores_nothing", func(t *testing.T) {
		resp := report(t, c, stars(4, 4, 2))
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Nil(t, resp.Entry)
		require.Zero(t, resp.ClaimToken)
		require.Nil(t, stored(t, env, 4))
	})

	t.Run("claimed_younger_than_60s_stores_counts", func(t *testing.T) {
		token := claim(t, c, 5)
		env.Clock.Advance(59 * time.Second)
		resp := report(t, c, stars(5, 7, 1))
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Zero(t, resp.ClaimToken)
		require.EqualValues(t, 7, resp.Entry.Upvotes)
		row := stored(t, env, 5)
		require.Equal(t, "claimed", row.State)
		require.EqualValues(t, 7, row.Upvotes)
		require.EqualValues(t, 1, row.Downvotes)
		require.EqualValues(t, token, *row.ClaimToken)
		require.True(t, env.Clock.Now().Equal(row.UpdatedAt))
	})

	t.Run("claimed_exactly_60s_has_expired", func(t *testing.T) {
		first := claim(t, c, 6)
		env.Clock.Advance(60 * time.Second)
		resp := report(t, c, stars(6, 3, 0))
		require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
		require.NotEqual(t, first, resp.ClaimToken)
	})

	t.Run("claimed_expired_at_required_creates", func(t *testing.T) {
		first := claim(t, c, 7)
		env.Clock.Advance(61 * time.Second)
		resp := report(t, c, stars(7, 5, 1))
		require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
		require.NotZero(t, resp.ClaimToken)
		require.NotEqual(t, first, resp.ClaimToken)
		row := stored(t, env, 7)
		require.Equal(t, "claimed", row.State)
		require.EqualValues(t, resp.ClaimToken, *row.ClaimToken)
		require.True(t, env.Clock.Now().Equal(*row.ClaimedAt))
		require.EqualValues(t, 5, row.Upvotes)
		require.EqualValues(t, 1, row.Downvotes)
	})

	t.Run("claimed_expired_below_required_deletes_the_entry", func(t *testing.T) {
		claim(t, c, 8)
		env.Clock.Advance(61 * time.Second)
		resp := report(t, c, stars(8, 1, 0))
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Nil(t, resp.Entry)
		require.Nil(t, stored(t, env, 8))
	})

	t.Run("claimed_expired_below_required_after_a_post_turns_off", func(t *testing.T) {
		post(t, c, 18)
		postedAt := env.Clock.Now()
		moved := stars(18, 5, 0)
		moved.BoardChannelId = otherBoard
		require.Equal(t, starboardv1.Action_ACTION_MOVE, report(t, c, moved).Action)
		env.Clock.Advance(61 * time.Second)
		below := stars(18, 1, 0)
		below.BoardChannelId = otherBoard
		resp := report(t, c, below)
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Zero(t, resp.ClaimToken)
		require.NotNil(t, resp.Entry)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_OFF, resp.Entry.State)
		require.EqualValues(t, 1, resp.Entry.Upvotes)
		require.Nil(t, resp.Entry.Post)
		row := stored(t, env, 18)
		require.Equal(t, "off", row.State)
		require.Nil(t, row.ClaimToken)
		require.Nil(t, row.ClaimedAt)
		require.EqualValues(t, 1, row.Upvotes)
		require.Zero(t, row.Downvotes)
		require.True(t, postedAt.Equal(*row.FirstPostedAt))
		require.True(t, env.Clock.Now().Equal(row.UpdatedAt))
	})

	t.Run("posted_below_remove_at_deletes", func(t *testing.T) {
		post(t, c, 9)
		resp := report(t, c, stars(9, 1, 1))
		require.Equal(t, starboardv1.Action_ACTION_DELETE, resp.Action)
		require.Zero(t, resp.ClaimToken)
		require.Equal(t, postOf(9).MessageId, resp.OldPost.MessageId)
		require.Equal(t, uint64(testBoard), resp.OldPost.ChannelId)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_OFF, resp.Entry.State)
		require.Nil(t, resp.Entry.Post)
		row := stored(t, env, 9)
		require.Equal(t, "off", row.State)
		require.Nil(t, row.PostChannel)
		require.Nil(t, row.PostMessage)
		require.Nil(t, row.CountMessage)
		require.Nil(t, row.ClaimToken)
		require.EqualValues(t, 1, row.Upvotes)
		require.EqualValues(t, 1, row.Downvotes)
	})

	t.Run("posted_at_remove_at_deletes_with_the_count_message", func(t *testing.T) {
		token := claim(t, c, 10)
		forward := &starboardv1.Post{ChannelId: testBoard, MessageId: 6010, CountMessageId: 6011}
		require.True(t, confirm(t, c, 10, token, forward).Kept)
		resp := report(t, c, stars(10, 2, 0))
		require.Equal(t, starboardv1.Action_ACTION_DELETE, resp.Action)
		require.Equal(t, forward.MessageId, resp.OldPost.MessageId)
		require.Equal(t, forward.CountMessageId, resp.OldPost.CountMessageId)
	})

	t.Run("posted_other_board_moves", func(t *testing.T) {
		post(t, c, 11)
		req := stars(11, 5, 0)
		req.BoardChannelId = otherBoard
		resp := report(t, c, req)
		require.Equal(t, starboardv1.Action_ACTION_MOVE, resp.Action)
		require.NotZero(t, resp.ClaimToken)
		require.Equal(t, postOf(11).MessageId, resp.OldPost.MessageId)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_CLAIMED, resp.Entry.State)
		require.Equal(t, uint64(otherBoard), resp.Entry.BoardChannelId)
		row := stored(t, env, 11)
		require.Equal(t, "claimed", row.State)
		require.EqualValues(t, resp.ClaimToken, *row.ClaimToken)
		require.True(t, env.Clock.Now().Equal(*row.ClaimedAt))
		require.EqualValues(t, otherBoard, *row.BoardChannel)
		require.Nil(t, row.PostChannel)
		require.Nil(t, row.PostMessage)
		require.Nil(t, row.CountMessage)
		require.EqualValues(t, 5, row.Upvotes)
	})

	t.Run("posted_locked_below_remove_at_updates", func(t *testing.T) {
		post(t, c, 12)
		setFlags(t, env, 12, true, false, false)
		resp := report(t, c, stars(12, 0, 4))
		require.Equal(t, starboardv1.Action_ACTION_UPDATE, resp.Action)
		require.Nil(t, resp.OldPost)
		require.Equal(t, postOf(12).MessageId, resp.Entry.Post.MessageId)
		require.True(t, resp.Entry.Flags.Locked)
		row := stored(t, env, 12)
		require.Equal(t, "posted", row.State)
		require.EqualValues(t, 4, row.Downvotes)
	})

	t.Run("posted_locked_other_board_updates", func(t *testing.T) {
		post(t, c, 13)
		setFlags(t, env, 13, true, false, false)
		req := stars(13, 6, 0)
		req.BoardChannelId = otherBoard
		resp := report(t, c, req)
		require.Equal(t, starboardv1.Action_ACTION_UPDATE, resp.Action)
		require.Zero(t, resp.ClaimToken)
		row := stored(t, env, 13)
		require.Equal(t, "posted", row.State)
		require.EqualValues(t, testBoard, *row.BoardChannel)
		require.EqualValues(t, postOf(13).MessageId, *row.PostMessage)
		require.EqualValues(t, 6, row.Upvotes)
	})

	t.Run("posted_otherwise_updates", func(t *testing.T) {
		post(t, c, 14)
		env.Clock.Advance(time.Minute)
		resp := report(t, c, stars(14, 8, 2))
		require.Equal(t, starboardv1.Action_ACTION_UPDATE, resp.Action)
		require.Nil(t, resp.OldPost)
		require.Equal(t, postOf(14).MessageId, resp.Entry.Post.MessageId)
		row := stored(t, env, 14)
		require.Equal(t, "posted", row.State)
		require.EqualValues(t, 8, row.Upvotes)
		require.EqualValues(t, 2, row.Downvotes)
		require.True(t, env.Clock.Now().Equal(row.UpdatedAt))
	})

	t.Run("off_original_deleted_changes_nothing", func(t *testing.T) {
		turnOff(t, c, 15)
		_, err := env.Pool.Exec(context.Background(),
			`UPDATE starboard_entries SET original_deleted = true WHERE message_id = 15`)
		require.NoError(t, err)
		before := stored(t, env, 15)
		resp := report(t, c, stars(15, 9, 0))
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.True(t, resp.Entry.OriginalDeleted)
		require.Equal(t, before, stored(t, env, 15))
	})

	t.Run("off_at_required_creates", func(t *testing.T) {
		turnOff(t, c, 16)
		resp := report(t, c, stars(16, 4, 0))
		require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
		require.NotZero(t, resp.ClaimToken)
		row := stored(t, env, 16)
		require.Equal(t, "claimed", row.State)
		require.EqualValues(t, resp.ClaimToken, *row.ClaimToken)
		require.True(t, env.Clock.Now().Equal(*row.ClaimedAt))
		require.EqualValues(t, 4, row.Upvotes)
	})

	t.Run("off_otherwise_stores_counts", func(t *testing.T) {
		turnOff(t, c, 17)
		resp := report(t, c, stars(17, 0, 0))
		require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
		require.Equal(t, starboardv1.EntryState_ENTRY_STATE_OFF, resp.Entry.State)
		row := stored(t, env, 17)
		require.Equal(t, "off", row.State)
		require.Zero(t, row.Upvotes)
	})
}

func TestADeletedPostIsQueued(t *testing.T) {
	t.Run("copy", func(t *testing.T) {
		c, env := setup(t)
		post(t, c, 1)
		env.Clock.Advance(time.Minute)
		require.Equal(t, starboardv1.Action_ACTION_DELETE, report(t, c, stars(1, 2, 0)).Action)
		rows := queued(t, env, testGuild)
		require.Len(t, rows, 1)
		require.Equal(t, int64(testBoard), rows[0].Channel)
		require.EqualValues(t, postOf(1).MessageId, rows[0].Message)
		require.True(t, env.Clock.Now().Equal(*rows[0].HandedOutAt))
	})

	t.Run("forward", func(t *testing.T) {
		c, env := setup(t)
		postForward(t, c, 1)
		env.Clock.Advance(time.Minute)
		require.Equal(t, starboardv1.Action_ACTION_DELETE, report(t, c, stars(1, 2, 0)).Action)
		rows := queued(t, env, testGuild)
		require.Len(t, rows, 2)
		for i, message := range []uint64{postOf(1).MessageId, 1 + 9000} {
			require.Equal(t, int64(testBoard), rows[i].Channel)
			require.EqualValues(t, message, rows[i].Message)
			require.True(t, env.Clock.Now().Equal(*rows[i].HandedOutAt))
		}
	})
}

func TestAMovedPostIsQueued(t *testing.T) {
	c, env := setup(t)
	post(t, c, 1)
	env.Clock.Advance(time.Minute)
	moved := stars(1, 5, 0)
	moved.BoardChannelId = otherBoard
	require.Equal(t, starboardv1.Action_ACTION_MOVE, report(t, c, moved).Action)
	rows := queued(t, env, testGuild)
	require.Len(t, rows, 1)
	require.Equal(t, int64(testBoard), rows[0].Channel)
	require.EqualValues(t, postOf(1).MessageId, rows[0].Message)
	require.True(t, env.Clock.Now().Equal(*rows[0].HandedOutAt))
}

func TestAnEntryIsOnlyCreatedForARegisteredGuild(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	const guild = 20 << 22
	in := func(message uint64, up uint32) *starboardv1.ReportStarsRequest {
		req := stars(message, up, 0)
		req.GuildId = guild
		return req
	}
	requireNoEntry := func(message uint64) {
		t.Helper()
		resp, err := c.GetEntry(ctx, &starboardv1.GetEntryRequest{GuildId: guild, MessageId: message})
		require.NoError(t, err)
		require.Nil(t, resp.Entry)
	}

	_, err := hubv1.NewGuildServiceClient(env.Conn(t, "alpha")).GuildJoined(ctx, &hubv1.GuildJoinedRequest{GuildId: guild})
	require.NoError(t, err)
	_, err = c.ReportStars(ctx, in(1, 5))
	requireNotRegistered(t, err)
	requireNoEntry(1)
	below, err := c.ReportStars(ctx, in(1, 2))
	require.NoError(t, err)
	require.Equal(t, starboardv1.Action_ACTION_NONE, below.Action)

	join(t, env, guild)
	created, err := c.ReportStars(ctx, in(1, 5))
	require.NoError(t, err)
	require.Equal(t, starboardv1.Action_ACTION_CREATE, created.Action)

	_, err = hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot)).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: guild})
	require.NoError(t, err)
	_, err = c.ReportStars(ctx, in(2, 5))
	requireNotRegistered(t, err)
	requireNoEntry(2)
	known, err := c.ReportStars(ctx, in(1, 6))
	require.NoError(t, err)
	require.EqualValues(t, 6, known.Entry.Upvotes)
}

func TestOnlyOneOfTwoConcurrentReportsCreates(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const workers = 20
	start := make(chan struct{})
	actions := make([]starboardv1.Action, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp, err := c.ReportStars(ctx, stars(1, 5, 0))
			errs[i] = err
			if err == nil {
				actions[i] = resp.Action
			}
		}()
	}
	close(start)
	wg.Wait()

	creates := 0
	for i := range workers {
		require.NoError(t, errs[i])
		if actions[i] == starboardv1.Action_ACTION_CREATE {
			creates++
		} else {
			require.Equal(t, starboardv1.Action_ACTION_NONE, actions[i])
		}
	}
	require.Equal(t, 1, creates)
	require.Equal(t, "claimed", stored(t, env, 1).State)
}

func TestReportStarsValidatesItsInput(t *testing.T) {
	c, _ := setup(t)
	tests := []struct {
		name   string
		mutate func(*starboardv1.ReportStarsRequest)
		want   hubv1.Reason
	}{
		{"remove_at equal to required", func(r *starboardv1.ReportStarsRequest) { r.RemoveAt = 3 }, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"required zero", func(r *starboardv1.ReportStarsRequest) { r.Required = 0 }, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"required too high", func(r *starboardv1.ReportStarsRequest) { r.Required = 1001 }, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"upvotes beyond the column", func(r *starboardv1.ReportStarsRequest) { r.Upvotes = 1 << 31 }, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"downvotes beyond the column", func(r *starboardv1.ReportStarsRequest) { r.Downvotes = 1 << 31 }, hubv1.Reason_REASON_INVALID_THRESHOLD},
		{"guild zero", func(r *starboardv1.ReportStarsRequest) { r.GuildId = 0 }, hubv1.Reason_REASON_INVALID_ID},
		{"channel zero", func(r *starboardv1.ReportStarsRequest) { r.ChannelId = 0 }, hubv1.Reason_REASON_INVALID_ID},
		{"message zero", func(r *starboardv1.ReportStarsRequest) { r.MessageId = 0 }, hubv1.Reason_REASON_INVALID_ID},
		{"author zero", func(r *starboardv1.ReportStarsRequest) { r.AuthorId = 0 }, hubv1.Reason_REASON_INVALID_ID},
		{"board zero", func(r *starboardv1.ReportStarsRequest) { r.BoardChannelId = 0 }, hubv1.Reason_REASON_INVALID_ID},
		{"message 2^63", func(r *starboardv1.ReportStarsRequest) { r.MessageId = 1 << 63 }, hubv1.Reason_REASON_INVALID_ID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := stars(1, 5, 0)
			tt.mutate(req)
			_, err := c.ReportStars(context.Background(), req)
			requireReason(t, err, tt.want)
		})
	}
}

func TestFrozenFlagsOutliveTheEntry(t *testing.T) {
	c, env := setup(t)
	post(t, c, 1)
	markRemoved(t, c, postOf(1).MessageId, starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE)

	_, err := env.Pool.Exec(context.Background(), `DELETE FROM starboard_entries WHERE guild_id = $1 AND message_id = 1`, int64(testGuild))
	require.NoError(t, err)

	resp := report(t, c, stars(1, 9, 0))
	require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
	require.Nil(t, resp.Entry)
	require.Nil(t, stored(t, env, 1))
}

func TestAReportWaitingOnTheEntryDoesNotPostAMessageFrozenMeanwhile(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	turnOff(t, c, 1)

	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SELECT 1 FROM starboard_entries WHERE guild_id = $1 AND message_id = 1 FOR UPDATE`, int64(testGuild))
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `
		INSERT INTO starboard_message_flags (guild_id, message_id, frozen, updated_at) VALUES ($1, 1, true, $2)`,
		int64(testGuild), env.Clock.Now())
	require.NoError(t, err)

	done := reportInBackground(ctx, c, stars(1, 5, 0))
	waitForACallBlockedOnALock(t, env)
	require.NoError(t, tx.Commit(ctx))

	resp := <-done
	require.NotNil(t, resp)
	require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
	require.Equal(t, "off", stored(t, env, 1).State)
}

func TestAClaimGivenAfterWaitingOnTheEntryStartsAfterTheWait(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	turnOff(t, c, 1)

	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SELECT 1 FROM starboard_entries WHERE guild_id = $1 AND message_id = 1 FOR UPDATE`, int64(testGuild))
	require.NoError(t, err)

	done := reportInBackground(ctx, c, stars(1, 5, 0))
	waitForACallBlockedOnALock(t, env)
	env.Clock.Advance(2 * time.Minute)
	require.NoError(t, tx.Commit(ctx))

	resp := <-done
	require.NotNil(t, resp)
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	require.True(t, env.Clock.Now().Equal(*stored(t, env, 1).ClaimedAt))
	require.Equal(t, starboardv1.Action_ACTION_NONE, report(t, c, stars(1, 5, 0)).Action)
}

func TestAReportWaitingOnAnotherReportsInsertDecidesWithTheTimeAfterTheWait(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tx := beginAnotherReportsInsert(ctx, t, env)

	done := reportInBackground(ctx, c, stars(1, 5, 0))
	waitForACallBlockedOnALock(t, env)
	env.Clock.Advance(2 * time.Minute)
	require.NoError(t, tx.Commit(ctx))

	resp := <-done
	require.NotNil(t, resp)
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	require.True(t, env.Clock.Now().Equal(*stored(t, env, 1).ClaimedAt))
}

func TestAClaimInsertedAfterWaitingOnARolledBackInsertStartsAfterTheWait(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tx := beginAnotherReportsInsert(ctx, t, env)

	done := reportInBackground(ctx, c, stars(1, 5, 0))
	waitForACallBlockedOnALock(t, env)
	env.Clock.Advance(2 * time.Minute)
	require.NoError(t, tx.Rollback(ctx))

	resp := <-done
	require.NotNil(t, resp)
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	require.True(t, env.Clock.Now().Equal(*stored(t, env, 1).ClaimedAt))
	require.True(t, confirm(t, c, 1, resp.ClaimToken, postOf(1)).Kept)
}

func turnOff(t *testing.T, c starboardv1.EntryServiceClient, message uint64) {
	t.Helper()
	post(t, c, message)
	require.Equal(t, starboardv1.Action_ACTION_DELETE, report(t, c, stars(message, 2, 0)).Action)
}

func reportInBackground(ctx context.Context, c starboardv1.EntryServiceClient, req *starboardv1.ReportStarsRequest) <-chan *starboardv1.ReportStarsResponse {
	done := make(chan *starboardv1.ReportStarsResponse, 1)
	go func() {
		resp, err := c.ReportStars(ctx, req)
		if err != nil {
			resp = nil
		}
		done <- resp
	}()
	return done
}

func beginAnotherReportsInsert(ctx context.Context, t *testing.T, env *testkit.Env) pgx.Tx {
	t.Helper()
	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { tx.Rollback(context.Background()) }) //nolint:errcheck
	_, err = tx.Exec(ctx, `
		INSERT INTO starboard_entries (guild_id, message_id, channel_id, author_id, upvotes, board_channel_id, state,
			claim_token, claimed_at, created_at, updated_at)
		VALUES ($1, 1, $2, $3, 5, $4, 'claimed', 7, $5, $5, $5)`,
		int64(testGuild), int64(testChannel), int64(testAuthor), int64(testBoard), env.Clock.Now())
	require.NoError(t, err)
	return tx
}

func requireNotRegistered(t *testing.T, err error) {
	t.Helper()
	require.Equal(t, codes.NotFound, status.Code(err), err)
	require.Equal(t, hubv1.Reason_REASON_GUILD_NOT_REGISTERED, server.ReasonOf(err), err)
}
