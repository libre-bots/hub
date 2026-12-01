package config_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	hubv1 "github.com/libre-bots/hub/gen/librebots/hub/v1"
	starboardv1 "github.com/libre-bots/hub/gen/librebots/starboard/v1"
	"github.com/libre-bots/hub/internal/server"
	"github.com/libre-bots/hub/internal/starboard"
	"github.com/libre-bots/hub/internal/starboard/config"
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
	var created atomic.Int32
	n := &onPublish{Notifier: server.NewLocalNotifier(8), hook: func(e server.Event) {
		if e.Topic == config.TopicConfig && e.GuildID == gid(2) {
			created.Add(1)
		}
	}}
	env := testkit.New(t, testkit.WithNotifier(n), testkit.WithServerSetup(starboard.Register))
	join(t, env, gid(2))
	c := starboardv1.NewConfigServiceClient(env.Conn(t, starboard.Bot))
	held := holdConfigLock(t, env, gid(2))

	var wg sync.WaitGroup
	resps := make([]*starboardv1.GetConfigResponse, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() {
			resps[i], errs[i] = c.GetConfig(context.Background(), &starboardv1.GetConfigRequest{GuildId: gid(2)})
		})
	}
	waitForLockWaiters(t, env, "advisory", "LockStarboardConfig", 2)
	require.NoError(t, held.Rollback(context.Background()))
	wg.Wait()
	for i := range 2 {
		require.NoError(t, errs[i])
		require.True(t, proto.Equal(defaultConfig(gid(2)), resps[i].Config), resps[i].Config)
	}
	require.EqualValues(t, 1, created.Load())
}

func TestAWholeResetWaitsForGetConfigToLoadTheDefaultsItCreates(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	tiersLock, err := env.Pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tiersLock.Rollback(ctx) })
	_, err = tiersLock.Exec(ctx, `LOCK TABLE starboard_tiers IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)
	// Off the pool: it may hold only four connections, which the tiers lock, both calls and the polls fill.
	conn, err := pgx.Connect(ctx, env.Pool.Config().ConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(ctx) })
	settingsLock, err := conn.Begin(ctx)
	require.NoError(t, err)

	var got *starboardv1.GetConfigResponse
	created := make(chan error, 1)
	go func() {
		var err error
		got, err = c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: gid(1)})
		created <- err
	}()
	waitForLockWaiters(t, env, "relation", "DeleteStarboardTiers", 1)
	reset := make(chan error, 1)
	go func() {
		_, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: gid(1)})
		reset <- err
	}()
	waitForLockWaiters(t, env, "advisory", "LockStarboardConfig", 1)
	// A transaction that already locked the table reads past this queued lock; one begun after the commit waits.
	locked := make(chan error, 1)
	go func() {
		_, err := settingsLock.Exec(ctx, `LOCK TABLE starboard_settings IN ACCESS EXCLUSIVE MODE`)
		locked <- err
	}()
	waitForLockWaiters(t, env, "relation", "LOCK TABLE starboard_settings", 1)
	require.NoError(t, tiersLock.Rollback(ctx))

	select {
	case err := <-created:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		require.FailNow(t, "GetConfig loaded the config after its commit")
	}
	require.True(t, proto.Equal(defaultConfig(gid(1)), got.Config), got.Config)
	require.NoError(t, <-locked)
	require.NoError(t, settingsLock.Rollback(ctx))
	require.NoError(t, <-reset)
	settings, emojis := storedConfig(t, env, gid(1))
	require.Zero(t, settings)
	require.Empty(t, emojis)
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

func TestAWholeResetRacingGetConfigLeavesNoConfigOrTheDefaults(t *testing.T) {
	c, env := setup(t)
	ctx := context.Background()
	orders := []struct {
		name       string
		resetFirst bool
	}{
		{"ResetFirst", true},
		{"GetConfigFirst", false},
	}
	for i, tt := range orders {
		t.Run(tt.name, func(t *testing.T) {
			guild := gid(uint64(3 + i))
			var got *starboardv1.GetConfigResponse
			getConfig := func() (err error) {
				got, err = c.GetConfig(ctx, &starboardv1.GetConfigRequest{GuildId: guild})
				return err
			}
			reset := func() error {
				_, err := c.ResetSettings(ctx, &starboardv1.ResetSettingsRequest{GuildId: guild})
				return err
			}
			first, second := getConfig, reset
			if tt.resetFirst {
				first, second = reset, getConfig
			}

			held := holdConfigLock(t, env, guild)
			done := make(chan error, 2)
			go func() { done <- first() }()
			waitForLockWaiters(t, env, "advisory", "LockStarboardConfig", 1)
			go func() { done <- second() }()
			waitForLockWaiters(t, env, "advisory", "LockStarboardConfig", 2)
			require.NoError(t, held.Rollback(ctx))
			require.NoError(t, <-done)
			require.NoError(t, <-done)

			require.True(t, proto.Equal(defaultConfig(guild), got.Config), got.Config)
			settings, emojis := storedConfig(t, env, guild)
			if settings == 0 {
				require.Empty(t, emojis)
			} else {
				require.Equal(t, []string{"⭐"}, emojis)
			}
		})
	}
}

type onPublish struct {
	server.Notifier
	hook func(server.Event)
}

func (n *onPublish) Publish(ctx context.Context, e server.Event) error {
	err := n.Notifier.Publish(ctx, e)
	n.hook(e)
	return err
}
