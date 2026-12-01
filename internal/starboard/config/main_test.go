package config_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/store/sqlc"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestMain(m *testing.M) {
	testkit.Main(m)
}

func gid(n uint64) uint64 { return n << 22 }

func setup(t *testing.T) (starboardv1.ConfigServiceClient, *testkit.Env) {
	t.Helper()
	env := testkit.New(t, testkit.WithServerSetup(starboard.Register))
	join(t, env, gid(1), gid(2), gid(3), gid(4), gid(5), gid(7))
	return starboardv1.NewConfigServiceClient(env.Conn(t, starboard.Bot)), env
}

func join(t *testing.T, env *testkit.Env, guilds ...uint64) {
	t.Helper()
	c := hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot))
	for _, guild := range guilds {
		_, err := c.GuildJoined(context.Background(), &hubv1.GuildJoinedRequest{GuildId: guild})
		require.NoError(t, err)
	}
}

func update(c starboardv1.ConfigServiceClient, s *starboardv1.Settings, paths ...string) (*starboardv1.UpdateSettingsResponse, error) {
	return c.UpdateSettings(context.Background(), &starboardv1.UpdateSettingsRequest{
		Settings:   s,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
	})
}

func requireReason(t *testing.T, err error, want hubv1.Reason) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, status.Code(err), err)
	require.Equal(t, want, server.ReasonOf(err), err)
}

func unicode(s string) *starboardv1.Emoji {
	return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_Unicode{Unicode: s}}
}

func custom(id uint64) *starboardv1.Emoji {
	return &starboardv1.Emoji{Emoji: &starboardv1.Emoji_CustomId{CustomId: id}}
}

func up(e *starboardv1.Emoji) *starboardv1.BoardEmoji {
	return &starboardv1.BoardEmoji{Emoji: e, Kind: starboardv1.EmojiKind_EMOJI_KIND_UP}
}

func defaultConfig(guild uint64) *starboardv1.Config {
	return &starboardv1.Config{
		Settings: &starboardv1.Settings{
			GuildId: guild, Required: 3,
			ReactOnPost:   starboardv1.ReactOnPost_REACT_ON_POST_UPVOTE,
			SyncEdits:     true,
			SyncDeletes:   true,
			OnPostDeleted: starboardv1.OnPostDeleted_ON_POST_DELETED_FREEZE,
			NameStyle:     starboardv1.NameStyle_NAME_STYLE_DISPLAY_NAME,
			ShowAvatar:    true,
			ShowReply:     true,
			JumpLink:      starboardv1.JumpLink_JUMP_LINK_MENTION,
			PostStyle:     starboardv1.PostStyle_POST_STYLE_COPY,
			MaxContent:    1000, MaxImages: 4, MaxEmbeds: 4,
		},
		Emojis: []*starboardv1.BoardEmoji{up(unicode("⭐"))},
	}
}

func holdConfigLock(t *testing.T, env *testkit.Env, guild uint64) pgx.Tx {
	t.Helper()
	ctx := context.Background()
	tx, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	require.NoError(t, sqlc.New(tx).LockStarboardConfig(ctx, int64(guild)))
	return tx
}

func waitForLockWaiters(t *testing.T, env *testkit.Env, waitEvent, statement string, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND wait_event = $1
				AND query LIKE '%' || $2 || '%'`, waitEvent, statement).Scan(&waiting)
		return err == nil && waiting == n
	}, 10*time.Second, 10*time.Millisecond)
}

func storedConfig(t *testing.T, env *testkit.Env, guild uint64) (settings int, emojis []string) {
	t.Helper()
	err := env.Pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM starboard_settings WHERE guild_id = $1),
		ARRAY(SELECT coalesce(unicode, custom_id::text) FROM starboard_emojis WHERE guild_id = $1 ORDER BY scope, position)`,
		int64(guild)).Scan(&settings, &emojis)
	require.NoError(t, err)
	return settings, emojis
}
