package starboard_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

const (
	testGuild   = 1 << 22
	testChannel = 20
	testAuthor  = 30
	testBoard   = 100
	otherBoard  = 101
)

type storedEntry struct {
	State          string
	Upvotes        int32
	Downvotes      int32
	BoardChannel   *int64
	PostChannel    *int64
	PostMessage    *int64
	CountMessage   *int64
	ClaimToken     *int64
	ClaimedAt      *time.Time
	OriginalDelete bool
	FirstPostedAt  *time.Time
	UpdatedAt      time.Time
}

func stored(t *testing.T, env *testkit.Env, message uint64) *storedEntry {
	t.Helper()
	var e storedEntry
	err := env.Pool.QueryRow(context.Background(), `
		SELECT state, upvotes, downvotes, board_channel_id, post_channel_id, post_message_id, count_message_id,
			claim_token, claimed_at, original_deleted, first_posted_at, updated_at
		FROM starboard_entries WHERE guild_id = $1 AND message_id = $2`, int64(testGuild), int64(message)).
		Scan(&e.State, &e.Upvotes, &e.Downvotes, &e.BoardChannel, &e.PostChannel, &e.PostMessage, &e.CountMessage,
			&e.ClaimToken, &e.ClaimedAt, &e.OriginalDelete, &e.FirstPostedAt, &e.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil
	}
	require.NoError(t, err)
	return &e
}

func setFlags(t *testing.T, env *testkit.Env, message uint64, locked, frozen, trashed bool) {
	t.Helper()
	_, err := env.Pool.Exec(context.Background(), `
		INSERT INTO starboard_message_flags (guild_id, message_id, locked, frozen, trashed, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (guild_id, message_id) DO UPDATE SET locked = $3, frozen = $4, trashed = $5`,
		int64(testGuild), int64(message), locked, frozen, trashed, env.Clock.Now())
	require.NoError(t, err)
}

func stars(message uint64, up, down uint32) *starboardv1.ReportStarsRequest {
	return &starboardv1.ReportStarsRequest{
		GuildId: testGuild, ChannelId: testChannel, MessageId: message, AuthorId: testAuthor,
		Upvotes: up, Downvotes: down, BoardChannelId: testBoard, Required: 3, RemoveAt: 2,
	}
}

func report(t *testing.T, c starboardv1.StarboardServiceClient, req *starboardv1.ReportStarsRequest) *starboardv1.ReportStarsResponse {
	t.Helper()
	resp, err := c.ReportStars(context.Background(), req)
	require.NoError(t, err)
	return resp
}

func postOf(message uint64) *starboardv1.Post {
	return &starboardv1.Post{ChannelId: testBoard, MessageId: message + 5000}
}

func confirm(t *testing.T, c starboardv1.StarboardServiceClient, message, token uint64, post *starboardv1.Post) *starboardv1.ConfirmPostResponse {
	t.Helper()
	resp, err := c.ConfirmPost(context.Background(), &starboardv1.ConfirmPostRequest{
		GuildId: testGuild, MessageId: message, ClaimToken: token, Post: post,
	})
	require.NoError(t, err)
	return resp
}

func claim(t *testing.T, c starboardv1.StarboardServiceClient, message uint64) uint64 {
	t.Helper()
	resp := report(t, c, stars(message, 3, 0))
	require.Equal(t, starboardv1.Action_ACTION_CREATE, resp.Action)
	return resp.ClaimToken
}

func post(t *testing.T, c starboardv1.StarboardServiceClient, message uint64) {
	t.Helper()
	require.True(t, confirm(t, c, message, claim(t, c, message), postOf(message)).Kept)
}

func turnOff(t *testing.T, c starboardv1.StarboardServiceClient, message uint64) {
	t.Helper()
	post(t, c, message)
	require.Equal(t, starboardv1.Action_ACTION_DELETE, report(t, c, stars(message, 2, 0)).Action)
}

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

func TestOnlyOneOfTwoConcurrentReportsCreates(t *testing.T) {
	c, env := setup(t)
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
			resp, err := c.ReportStars(context.Background(), stars(1, 5, 0))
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

func removeEntry(t *testing.T, c starboardv1.StarboardServiceClient, message uint64, deletePost bool) *starboardv1.RemoveEntryResponse {
	t.Helper()
	resp, err := c.RemoveEntry(context.Background(), &starboardv1.RemoveEntryRequest{GuildId: testGuild, MessageId: message, DeletePost: deletePost})
	require.NoError(t, err)
	return resp
}

func markRemoved(t *testing.T, c starboardv1.StarboardServiceClient, id uint64, action starboardv1.OnPostDeleted) *starboardv1.MarkPostRemovedResponse {
	t.Helper()
	resp, err := c.MarkPostRemoved(context.Background(), &starboardv1.MarkPostRemovedRequest{GuildId: testGuild, MessageId: id, OnPostDeleted: action})
	require.NoError(t, err)
	return resp
}

func storedFlags(t *testing.T, env *testkit.Env, message uint64) (frozen, trashed, exists bool) {
	t.Helper()
	err := env.Pool.QueryRow(context.Background(),
		`SELECT frozen, trashed FROM starboard_message_flags WHERE guild_id = $1 AND message_id = $2`,
		int64(testGuild), int64(message)).Scan(&frozen, &trashed)
	if err == pgx.ErrNoRows {
		return false, false, false
	}
	require.NoError(t, err)
	return frozen, trashed, true
}

func postForward(t *testing.T, c starboardv1.StarboardServiceClient, message uint64) {
	t.Helper()
	p := postOf(message)
	p.CountMessageId = message + 9000
	require.True(t, confirm(t, c, message, claim(t, c, message), p).Kept)
}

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
	_, err = c.ListEntriesByAuthor(context.Background(), &starboardv1.ListEntriesByAuthorRequest{})
	requireReason(t, err, hubv1.Reason_REASON_INVALID_ID)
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

func TestAReportWaitingOnTheEntryDoesNotPostAMessageFrozenMeanwhile(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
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

	done := make(chan *starboardv1.ReportStarsResponse, 1)
	go func() {
		resp, err := c.ReportStars(ctx, stars(1, 5, 0))
		if err != nil {
			resp = nil
		}
		done <- resp
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := env.Pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FOR UPDATE%'
				AND pid <> pg_backend_pid())`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 20*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))

	resp := <-done
	require.NotNil(t, resp)
	require.Equal(t, starboardv1.Action_ACTION_NONE, resp.Action)
	require.Equal(t, "off", stored(t, env, 1).State)
}

func TestStaleClaimsAreCleared(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	neverPosted := claim(t, c, 1)
	post(t, c, 2)
	moved := stars(2, 3, 0)
	moved.BoardChannelId = otherBoard
	require.Equal(t, starboardv1.Action_ACTION_MOVE, report(t, c, moved).Action)
	env.Clock.Advance(23 * time.Hour)
	claim(t, c, 3)
	env.Clock.Advance(2 * time.Hour)

	n, err := starboard.ClearStaleClaims(ctx, env.Pool, env.Clock.Now())
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	require.Nil(t, stored(t, env, 1))
	off := stored(t, env, 2)
	require.Equal(t, "off", off.State)
	require.Nil(t, off.ClaimToken)
	require.Nil(t, off.ClaimedAt)
	require.Nil(t, off.PostMessage)
	require.NotNil(t, off.FirstPostedAt)
	require.Equal(t, "claimed", stored(t, env, 3).State)
	require.False(t, confirm(t, c, 1, neverPosted, postOf(1)).Kept)
}

func TestClearingStaleClaimsSkipsEntriesInUse(t *testing.T) {
	c, env := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	claim(t, c, 1)
	env.Clock.Advance(25 * time.Hour)

	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, "SELECT 1 FROM starboard_entries WHERE guild_id = $1 AND message_id = 1 FOR UPDATE", int64(testGuild))
	require.NoError(t, err)

	n, err := starboard.ClearStaleClaims(ctx, env.Pool, env.Clock.Now())
	require.NoError(t, err)
	require.Zero(t, n)
	require.NoError(t, tx.Commit(ctx))

	n, err = starboard.ClearStaleClaims(ctx, env.Pool, env.Clock.Now())
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Nil(t, stored(t, env, 1))
}
