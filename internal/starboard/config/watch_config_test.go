package config_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/starboard/config"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestWatchSendsASnapshotOfItsShards(t *testing.T) {
	c, _ := setup(t)
	ctx := context.Background()
	for _, n := range []uint64{7, 4, 1, 2, 5, 3} {
		configure(t, c, gid(n), 5)
	}
	_, err := c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: gid(3), Emojis: []*starboardv1.BoardEmoji{up(unicode("a")), up(custom(9))}})
	require.NoError(t, err)
	_, err = c.SetTiers(ctx, &starboardv1.SetTiersRequest{GuildId: gid(3), Tiers: []*starboardv1.Tier{{Threshold: 8, Emoji: unicode("z")}, {Threshold: 6, Emoji: unicode("y")}}})
	require.NoError(t, err)

	stream := startWatch(t, c, shardSet(4, 1, 3))

	for _, n := range []uint64{1, 3, 5, 7} {
		resp := receiveConfig(t, stream)
		require.Equal(t, gid(n), resp.GetConfig().GetSettings().GetGuildId())
		require.EqualValues(t, 5, resp.Config.Settings.Required)
		if n == 3 {
			require.Len(t, resp.Config.Emojis, 2)
			require.Equal(t, "a", resp.Config.Emojis[0].Emoji.GetUnicode())
			require.Equal(t, uint64(9), resp.Config.Emojis[1].Emoji.GetCustomId())
			require.Len(t, resp.Config.Tiers, 2)
			require.EqualValues(t, 6, resp.Config.Tiers[0].Threshold)
			require.EqualValues(t, 8, resp.Config.Tiers[1].Threshold)
		} else {
			want := defaultConfig(gid(n))
			want.Settings.Required = 5
			require.True(t, proto.Equal(want, resp.Config), resp.Config)
		}
	}
	require.True(t, receiveConfig(t, stream).SnapshotDone)
}

func TestWatchSendsChangesOfItsShardsOnly(t *testing.T) {
	c, _ := setup(t)
	stream := startWatch(t, c, shardSet(4, 1))
	require.True(t, receiveConfig(t, stream).SnapshotDone)

	configure(t, c, gid(2), 6)
	configure(t, c, gid(1), 7)

	resp := receiveConfig(t, stream)
	require.Equal(t, gid(1), resp.GetConfig().GetSettings().GetGuildId())
	require.EqualValues(t, 7, resp.Config.Settings.Required)
}

func TestWatchAnnouncesARemovedConfig(t *testing.T) {
	c, _ := setup(t)
	configure(t, c, gid(1), 5)
	stream := startWatch(t, c, shardSet(4, 1))
	require.NotNil(t, receiveConfig(t, stream).Config)
	require.True(t, receiveConfig(t, stream).SnapshotDone)

	_, err := c.ResetSettings(context.Background(), &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
	require.NoError(t, err)

	resp := receiveConfig(t, stream)
	require.Nil(t, resp.Config)
	require.Equal(t, gid(1), resp.RemovedGuildId)
}

func TestWatchMissesNothingDuringTheSnapshot(t *testing.T) {
	var write func()
	n := &onSubscribe{Notifier: server.NewLocalNotifier(8), hook: func(server.Notifier) { write() }}
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithServerSetup(starboard.Register))
	join(t, env, gid(1))
	c := starboardv1.NewConfigServiceClient(env.Conn(t, starboard.Bot))
	configure(t, c, gid(1), 4)
	write = func() { configure(t, c, gid(1), 6) }

	stream := startWatch(t, c, shardSet(4, 1))

	for {
		resp := receiveConfig(t, stream)
		if resp.SnapshotDone {
			break
		}
	}
	resp := receiveConfig(t, stream)
	require.Equal(t, gid(1), resp.GetConfig().GetSettings().GetGuildId())
	require.EqualValues(t, 6, resp.Config.Settings.Required)
}

func TestWatchEndsWhenItFallsBehind(t *testing.T) {
	n := &onSubscribe{Notifier: server.NewLocalNotifier(1), hook: func(n server.Notifier) {
		for range 3 {
			require.NoError(t, n.Publish(context.Background(), server.Event{Topic: config.TopicConfig, Bot: starboard.Bot, GuildID: gid(1)}))
		}
	}}
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithServerSetup(starboard.Register))
	c := starboardv1.NewConfigServiceClient(env.Conn(t, starboard.Bot))
	stream := startWatch(t, c, shardSet(4, 1))

	var err error
	for err == nil {
		_, err = stream.Recv()
	}
	require.Equal(t, codes.Unavailable, status.Code(err), err)
}

func TestWatchRejectsBadShards(t *testing.T) {
	c, _ := setup(t)
	stream, err := c.WatchConfig(context.Background(), &starboardv1.WatchConfigRequest{Shards: shardSet(4, 4)})
	require.NoError(t, err)
	_, err = stream.Recv()
	requireReason(t, err, hubv1.Reason_REASON_INVALID_SHARDS)
}

type onSubscribe struct {
	server.Notifier
	hook func(server.Notifier)
}

func (n *onSubscribe) Subscribe(ctx context.Context, topic, bot string) <-chan server.Event {
	ch := n.Notifier.Subscribe(ctx, topic, bot)
	n.hook(n.Notifier)
	return ch
}

func shardSet(count uint32, ids ...uint32) *hubv1.ShardSet {
	return &hubv1.ShardSet{ShardIds: ids, ShardCount: count}
}

func startWatch(t *testing.T, c starboardv1.ConfigServiceClient, set *hubv1.ShardSet) starboardv1.ConfigService_WatchConfigClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	stream, err := c.WatchConfig(ctx, &starboardv1.WatchConfigRequest{Shards: set})
	require.NoError(t, err)
	_, err = stream.Header()
	require.NoError(t, err)
	return stream
}

func configure(t *testing.T, c starboardv1.ConfigServiceClient, guild uint64, required uint32) {
	t.Helper()
	_, err := update(c, &starboardv1.Settings{GuildId: guild, Required: required}, "required")
	require.NoError(t, err)
}

func receiveConfig(t *testing.T, stream starboardv1.ConfigService_WatchConfigClient) *starboardv1.WatchConfigResponse {
	t.Helper()
	resp, err := stream.Recv()
	require.NoError(t, err)
	return resp
}
