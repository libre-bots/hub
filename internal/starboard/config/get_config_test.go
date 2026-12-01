package config_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/testkit"
)

func TestGetConfigCreatesTheDefaults(t *testing.T) {
	c, _ := setup(t)
	resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.True(t, proto.Equal(defaultConfig(gid(1)), resp.Config), resp.Config)
}

func TestGetConfigOfAnExistingConfigPublishesNothing(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	configure(t, c, gid(1), 5)
	stream := startWatch(t, c, shardSet(1, 0))
	require.NotNil(t, receiveConfig(t, stream).Config)
	require.True(t, receiveConfig(t, stream).SnapshotDone)
	updatedAt := func() time.Time {
		var at time.Time
		require.NoError(t, env.Pool.QueryRow(ctx, `SELECT updated_at FROM starboard_settings WHERE guild_id = $1`, int64(gid(1))).Scan(&at))
		return at
	}
	before := updatedAt()
	env.Clock.Advance(time.Hour)

	resp, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.EqualValues(t, 5, resp.Config.Settings.Required)
	require.True(t, before.Equal(updatedAt()))

	received := make(chan *starboardv1.WatchConfigResponse, 1)
	go func() {
		if resp, err := stream.Recv(); err == nil {
			received <- resp
		}
	}()
	select {
	case resp := <-received:
		require.FailNow(t, "the watch got a message", "%v", resp)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestGetConfigOfAnUnregisteredGuildCreatesNothing(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	_, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(6)})
	requireNotRegistered(t, err)
	stream := startWatch(t, c, shardSet(4, 2))
	require.True(t, receiveConfig(t, stream).SnapshotDone)

	join(t, env, gid(6))
	resp, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(6)})
	require.NoError(t, err)
	require.True(t, proto.Equal(defaultConfig(gid(6)), resp.Config), resp.Config)
	require.True(t, proto.Equal(defaultConfig(gid(6)), receiveConfig(t, stream).Config))

	_, err = hubv1.NewGuildServiceClient(env.Conn(t, starboard.Bot)).GuildLeft(ctx, &hubv1.GuildLeftRequest{GuildId: gid(6)})
	require.NoError(t, err)
	_, err = c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(6)})
	requireNotRegistered(t, err)
}

func TestGetConfigCreatesTheDefaultsOnceWhenAskedTwiceAtOnce(t *testing.T) {
	c, _ := setup(t)
	var wg sync.WaitGroup
	resps := make([]*starboardv1.GetConfigResponse, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() {
			resps[i], errs[i] = c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(2)})
		})
	}
	wg.Wait()
	for i := range 2 {
		require.NoError(t, errs[i])
		require.True(t, proto.Equal(defaultConfig(gid(2)), resps[i].Config), resps[i].Config)
	}
}

func TestGetConfigCreatesTheDefaultsAgainWhenTheyAreRemovedBeforeTheLoad(t *testing.T) {
	var once sync.Once
	var removeConfig func()
	n := &onPublish{Notifier: server.NewLocalNotifier(8), hook: func() { once.Do(removeConfig) }}
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithServerSetup(starboard.Register))
	join(t, env, gid(1))
	c := starboardv1.NewConfigServiceClient(env.Conn(t, starboard.Bot))
	removeConfig = func() {
		for _, table := range []string{"starboard_settings", "starboard_emojis"} {
			_, err := env.Pool.Exec(context.Background(), `DELETE FROM `+table+` WHERE guild_id = $1`, int64(gid(1)))
			assert.NoError(t, err)
		}
	}

	resp, err := c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.True(t, proto.Equal(defaultConfig(gid(1)), resp.Config), resp.Config)
}

func TestGetConfigAfterAWholeResetCreatesTheDefaultsAgain(t *testing.T) {
	c, _ := setup(t)
	ctx := context.Background()
	stream := startWatch(t, c, shardSet(4, 1))
	require.True(t, receiveConfig(t, stream).SnapshotDone)

	_, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.True(t, proto.Equal(defaultConfig(gid(1)), receiveConfig(t, stream).Config))
	_, err = c.SetEmojis(ctx, &starboardv1.SetEmojisRequest{GuildId: gid(1), Emojis: []*starboardv1.BoardEmoji{up(unicode("👍"))}})
	require.NoError(t, err)
	thumbs := defaultConfig(gid(1))
	thumbs.Emojis = []*starboardv1.BoardEmoji{up(unicode("👍"))}
	require.True(t, proto.Equal(thumbs, receiveConfig(t, stream).Config))
	_, err = c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.Equal(t, gid(1), receiveConfig(t, stream).RemovedGuildId)

	resp, err := c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
	require.NoError(t, err)
	require.True(t, proto.Equal(defaultConfig(gid(1)), resp.Config), resp.Config)
	require.True(t, proto.Equal(defaultConfig(gid(1)), receiveConfig(t, stream).Config))
}

type onPublish struct {
	server.Notifier
	hook func()
}

func (n *onPublish) Publish(ctx context.Context, e server.Event) error {
	err := n.Notifier.Publish(ctx, e)
	n.hook()
	return err
}
