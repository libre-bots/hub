package entries_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/starboard"
)

func TestGetFiguresOfAnEmptyDatabaseIsZero(t *testing.T) {
	c, _ := setup(t)
	require.True(t, proto.Equal(&starboardv1.GetFiguresResponse{}, figures(t, c)))
}

func TestGetFiguresCountsPostsOnEnabledBoardsInGuildsTheBotIsIn(t *testing.T) {
	c, env := setup(t)
	const (
		left      = 2 << 22
		disabled  = 3 << 22
		unset     = 4 << 22
		empty     = 5 << 22
		otherBot  = 6 << 22
		neverSeen = 7 << 22
	)
	board := int64(testBoard)
	join(t, env, left, disabled, unset, empty)
	setBoard(t, env, testGuild, true, &board)
	setBoard(t, env, left, true, &board)
	setBoard(t, env, disabled, false, &board)
	setBoard(t, env, unset, false, nil)
	setBoard(t, env, empty, true, &board)
	setBoard(t, env, otherBot, true, &board)
	setBoard(t, env, neverSeen, true, &board)
	_, err := hubv1.NewGuildServiceClient(env.Conn(t, "alpha")).GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: otherBot})
	require.NoError(t, err)

	post(t, c, 1)
	postForward(t, c, 2)
	require.Equal(t, starboardv1.Action_ACTION_UPDATE, report(t, c, stars(2, 7, 1)).Action)
	claim(t, c, 3)
	post(t, c, 4)
	require.Equal(t, starboardv1.Action_ACTION_DELETE, report(t, c, stars(4, 1, 0)).Action)
	for _, guild := range []uint64{left, disabled, unset, otherBot, neverSeen} {
		insertPosted(t, env, guild, 1, 50)
	}
	_, err = hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot)).GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: left})
	require.NoError(t, err)

	want := &starboardv1.GetFiguresResponse{Posts: 2, Stars: 3 + 7, Boards: 2}
	got := figures(t, c)
	require.True(t, proto.Equal(want, got), got)
}
