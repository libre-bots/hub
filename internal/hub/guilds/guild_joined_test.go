package guilds_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestGuildJoinedRegistersGuild(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	resp, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{
		GuildId: gid(2), PreferredLocale: "de", MemberCount: 42,
	})
	require.NoError(t, err)
	require.Equal(t, "de", resp.Settings.Locale)
	require.Equal(t, "de", locale(t, c, gid(2)))
	r := loadRow(t, env, "alpha", gid(2))
	require.EqualValues(t, 42, r.memberCount)
	require.Equal(t, env.Clock.Now(), r.joinedAt)
	require.Equal(t, env.Clock.Now(), r.countedAt)
	require.Nil(t, r.leftAt)
}

func TestGuildJoinedDefaultsLocale(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "", 1)
	require.Equal(t, "en-US", locale(t, c, gid(2)))
}

func TestGuildJoinedTwiceKeepsJoinedAt(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	first := env.Clock.Now()
	join(t, c, gid(2), "de", 10)
	env.Clock.Advance(time.Hour)
	join(t, c, gid(2), "fr", 20)

	r := loadRow(t, env, "alpha", gid(2))
	require.Equal(t, first, r.joinedAt)
	require.EqualValues(t, 20, r.memberCount)
	require.Equal(t, first.Add(time.Hour), r.countedAt)
	require.Equal(t, "de", r.locale)
}

func TestRejoinKeepsLocale(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "en-US", 1)
	_, err := c.UpdateGuildSettings(context.Background(), &hubv1.UpdateGuildSettingsRequest{GuildId: gid(2), Locale: "de"})
	require.NoError(t, err)
	_, err = c.GuildLeft(context.Background(), &hubv1.GuildLeftRequest{GuildId: gid(2)})
	require.NoError(t, err)
	env.Clock.Advance(time.Hour)
	join(t, c, gid(2), "fr", 5)

	r := loadRow(t, env, "alpha", gid(2))
	require.Equal(t, "de", r.locale)
	require.Nil(t, r.leftAt)
	require.Equal(t, env.Clock.Now(), r.joinedAt)
}

func TestMemberCountIsClamped(t *testing.T) {
	env := testkit.New(t)
	c := client(t, env, "alpha")
	join(t, c, gid(2), "en-US", 1<<32-1)
	require.EqualValues(t, math.MaxInt32, loadRow(t, env, "alpha", gid(2)).memberCount)

	_, err := c.SyncGuilds(context.Background(), &hubv1.SyncGuildsRequest{
		Shards: shards(1, 0),
		Guilds: []*hubv1.SyncedGuild{{GuildId: gid(2), MemberCount: 1 << 31}},
	})
	require.NoError(t, err)
	require.EqualValues(t, math.MaxInt32, loadRow(t, env, "alpha", gid(2)).memberCount)
}
